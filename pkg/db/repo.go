/*
 * Copyright 2025 InfAI (CC SES)
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package db

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SENERGY-Platform/analytics-operator-repo-v2/lib"
	"github.com/SENERGY-Platform/analytics-operator-repo-v2/pkg/util"
	permV2Client "github.com/SENERGY-Platform/permissions-v2/pkg/client"
	permV2Model "github.com/SENERGY-Platform/permissions-v2/pkg/model"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type OperatorRepository interface {
	InsertOperator(ctx context.Context, operator lib.Operator) (id string, err error)
	UpdateOperator(ctx context.Context, id string, operator lib.Operator, auth string) (err error)
	PutOperatorVersion(ctx context.Context, id string, version lib.OperatorVersion, auth string) (created bool, err error)
	DeleteOperatorVersion(ctx context.Context, id string, label string, auth string, check func(lib.OperatorVersion) error) (err error)
	CheckAdministrate(ctx context.Context, ids []string, auth string) (err error)
	DeleteOperator(ctx context.Context, id string, auth string) (err error)
	DeleteOperators(ctx context.Context, ids []string, auth string) (err error)
	All(ctx context.Context, userId string, admin bool, args map[string][]string, auth string) (response lib.OperatorResponse, err error)
	FindOperator(ctx context.Context, id string, auth string) (flow lib.Operator, err error)
	SetOperatorOwner(ctx context.Context, id string, owner string) (operator lib.Operator, err error)
}

type MongoRepo struct {
	perm permV2Client.Client
	coll *mongo.Collection
}

func NewMongoRepo(ctx context.Context, perm permV2Client.Client, coll *mongo.Collection) (*MongoRepo, error) {
	_, err, _ := perm.SetTopicContext(ctx, permV2Client.InternalAdminToken, permV2Client.Topic{
		Id: PermV2InstanceTopic,
		DefaultPermissions: permV2Client.ResourcePermissions{
			RolePermissions: map[string]permV2Model.PermissionsMap{
				"admin": {
					Read:         true,
					Write:        true,
					Execute:      true,
					Administrate: true,
				},
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("set permissions topic: %w", err)
	}
	return &MongoRepo{perm: perm, coll: coll}, nil
}

func (r *MongoRepo) ValidateOperatorPermissions(ctx context.Context) (err error) {
	util.Logger.Debug("validate operator permissions")
	operators, err := r.allOperatorOwners(ctx)
	if err != nil {
		return
	}
	permResources, err, _ := r.perm.ListResourcesWithAdminPermissionContext(ctx, permV2Client.InternalAdminToken, PermV2InstanceTopic, permV2Client.ListOptions{})
	if err != nil {
		return
	}
	permResourceMap := map[string]permV2Client.Resource{}
	for _, permResource := range permResources {
		permResourceMap[permResource.Id] = permResource
	}

	dbIds := []string{}
	for _, operator := range operators {
		permissions := permV2Client.ResourcePermissions{
			UserPermissions:  map[string]permV2Client.PermissionsMap{},
			GroupPermissions: map[string]permV2Client.PermissionsMap{},
			RolePermissions:  map[string]permV2Model.PermissionsMap{},
		}
		operatorId := operator.Id.Hex()
		dbIds = append(dbIds, operatorId)
		resource, ok := permResourceMap[operatorId]
		if ok {
			if ownerHasFullPermissions(resource, operator.UserId) {
				// Already correct, and this runs for every operator on every
				// start — writing it back would be a wasted round trip.
				continue
			}
			permissions.UserPermissions = resource.ResourcePermissions.UserPermissions
			permissions.GroupPermissions = resource.GroupPermissions
			permissions.RolePermissions = resource.ResourcePermissions.RolePermissions
		}
		SetDefaultPermissions(operator, permissions)

		_, err, _ = r.perm.SetPermissionContext(ctx, permV2Client.InternalAdminToken, PermV2InstanceTopic, operatorId, permissions)
		if err != nil {
			return
		}
	}
	permResourceIds := maps.Keys(permResourceMap)

	for permResouceId := range permResourceIds {
		if !slices.Contains(dbIds, permResouceId) {
			err, _ = r.perm.RemoveResourceContext(ctx, permV2Client.InternalAdminToken, PermV2InstanceTopic, permResouceId)
			if err != nil {
				return
			}
			util.Logger.Debug(fmt.Sprintf("%s exists only in permissions-v2, now deleted", permResouceId))
		}
	}
	return
}

// InsertOperator stores the operator and returns its new id, hex encoded. The id is also
// returned when only the permission entry could not be written, because the document exists then.
func (r *MongoRepo) InsertOperator(ctx context.Context, operator lib.Operator) (id string, err error) {
	operator.DateCreated = time.Now()
	operator.DateUpdated = time.Now()
	version := int64(1)
	operator.Version = &version
	permissions := permV2Client.ResourcePermissions{
		GroupPermissions: map[string]permV2Client.PermissionsMap{},
		UserPermissions:  map[string]permV2Client.PermissionsMap{},
		RolePermissions:  map[string]permV2Model.PermissionsMap{},
	}
	SetDefaultPermissions(operator, permissions)
	if operator.Id != nil {
		operator.Id = nil
	}
	// Versions are written only through PutOperatorVersion, which validates them.
	operator.Versions = nil
	// An empty value means not set; the field stays out of the document then.
	if operator.SourceRepository != nil && *operator.SourceRepository == "" {
		operator.SourceRepository = nil
	}
	// Without the cancellation, with the trace: a client that hangs up mid-write
	// would otherwise leave the document in place and the permission entry unwritten.
	writeCtx := context.WithoutCancel(ctx)
	result, err := r.coll.InsertOne(writeCtx, operator)
	if err != nil {
		return "", err
	}

	id = result.InsertedID.(bson.ObjectID).Hex()
	_, err, _ = r.perm.SetPermissionContext(writeCtx, permV2Client.InternalAdminToken, PermV2InstanceTopic, id, permissions)
	return
}

// CheckAdministrate fails with lib.ErrMissingRights unless the caller may administrate every id.
// It is the check DeleteOperator and DeleteOperators make, exposed so that the service can run it
// before it asks other services about the operators.
func (r *MongoRepo) CheckAdministrate(ctx context.Context, ids []string, auth string) error {
	if len(ids) == 1 {
		return r.checkAdministrateOne(ctx, ids[0], auth)
	}
	return r.checkAdministrateMany(ctx, ids, auth)
}

func (r *MongoRepo) checkAdministrateOne(ctx context.Context, id string, auth string) error {
	ok, err, _ := r.perm.CheckPermissionContext(ctx, auth, PermV2InstanceTopic, id, permV2Client.Administrate)
	if err != nil {
		return err
	}
	if !ok {
		return lib.ErrMissingRights
	}
	return nil
}

func (r *MongoRepo) checkAdministrateMany(ctx context.Context, ids []string, auth string) error {
	okArr, err, _ := r.perm.CheckMultiplePermissionsContext(ctx, auth, PermV2InstanceTopic, ids, permV2Client.Administrate)
	if err != nil {
		return err
	}
	for id, ok := range okArr {
		if !ok {
			return fmt.Errorf("%w: id %s", lib.ErrMissingRights, id)
		}
	}
	return nil
}

func (r *MongoRepo) DeleteOperator(ctx context.Context, id string, auth string) (err error) {
	if err = r.checkAdministrateOne(ctx, id, auth); err != nil {
		return err
	}

	objID, err := objectID(id)
	if err != nil {
		return
	}
	req := bson.M{"_id": objID}
	// See InsertOperator: the delete and the permission removal belong together.
	writeCtx := context.WithoutCancel(ctx)
	res := r.coll.FindOneAndDelete(writeCtx, req)
	if res.Err() != nil {
		return notFound(res.Err())
	}
	err, _ = r.perm.RemoveResourceContext(writeCtx, permV2Client.InternalAdminToken, PermV2InstanceTopic, id)
	return
}

func (r *MongoRepo) DeleteOperators(ctx context.Context, ids []string, auth string) (err error) {
	if err = r.checkAdministrateMany(ctx, ids, auth); err != nil {
		return err
	}
	// One context for the whole batch: a client that hangs up halfway through must
	// not leave part of the ids deleted and the rest standing.
	ctx = context.WithoutCancel(ctx)
	var objID bson.ObjectID
	for _, id := range ids {
		objID, err = objectID(id)
		if err != nil {
			return
		}
		req := bson.M{"_id": objID}
		res := r.coll.FindOneAndDelete(ctx, req)
		if res.Err() != nil {
			return notFound(res.Err())
		}
		err, _ = r.perm.RemoveResourceContext(ctx, permV2Client.InternalAdminToken, PermV2InstanceTopic, id)
		if err != nil {
			return
		}
	}
	return
}

func (r *MongoRepo) UpdateOperator(ctx context.Context, id string, operator lib.Operator, auth string) (err error) {
	ok, err, _ := r.perm.CheckPermissionContext(ctx, auth, PermV2InstanceTopic, id, permV2Client.Write)
	if err != nil {
		return err
	}
	if !ok {
		return lib.ErrMissingRights
	}

	objId, err := objectID(id)
	if err != nil {
		return
	}
	stored, err := r.findStored(ctx, objId)
	if err != nil {
		return err
	}
	return r.applyUpdate(ctx, objId, stored, operator)
}

// applyUpdate writes the update on top of the stored document it was derived from. An operator
// with versions is written only while it still carries the revision read, because the top level
// is computed from the stored versions. Without versions the last write wins as before, unless a
// version was added since the read.
func (r *MongoRepo) applyUpdate(ctx context.Context, objId bson.ObjectID, stored lib.Operator, operator lib.Operator) error {
	set := bson.M{
		"name":           operator.Name,
		"description":    operator.Description,
		"image":          operator.Image,
		"cost":           operator.Cost,
		"deploymentType": operator.DeploymentType,
		"pub":            operator.Pub,
		"inputs":         operator.Inputs,
		"outputs":        operator.Outputs,
		"config_values":  operator.Config,
		"dateUpdated":    time.Now(),
	}
	unset := sourceRepositoryUpdate(set, operator.SourceRepository)
	// The body's versions are never read: they are only written by PutOperatorVersion.
	if newest, ok := lib.NewestVersion(stored.Versions); ok {
		if err := lib.CheckTopLevel(operator, newest); err != nil {
			return err
		}
		setNewestVersion(set, newest)
		return r.writeIf(ctx, bson.M{"_id": objId, "version": stored.Version}, set, unset...)
	}
	return r.writeIf(ctx, bson.M{"_id": objId, "versions.0": bson.M{"$exists": false}}, set, unset...)
}

// sourceRepositoryUpdate adds the source repository to set when the body gave one, and returns the
// fields to unset when it gave "". A body without it, as the web-ui sends, leaves the stored value
// alone; clearing removes the field so that reads omit it.
func sourceRepositoryUpdate(set bson.M, repository *string) (unset []string) {
	switch {
	case repository == nil:
		return nil
	case *repository == "":
		return []string{"source_repository"}
	}
	set["source_repository"] = *repository
	return nil
}

// PutOperatorVersion adds the version or replaces the one with the same label, and moves the
// top-level image, inputs, outputs and config_values to the newest version. created is true when
// the label was new.
func (r *MongoRepo) PutOperatorVersion(ctx context.Context, id string, version lib.OperatorVersion, auth string) (created bool, err error) {
	ok, err, _ := r.perm.CheckPermissionContext(ctx, auth, PermV2InstanceTopic, id, permV2Client.Write)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, lib.ErrMissingRights
	}

	objId, err := objectID(id)
	if err != nil {
		return false, err
	}
	stored, err := r.findStored(ctx, objId)
	if err != nil {
		return false, err
	}
	return r.applyVersionPut(ctx, objId, stored, version)
}

// applyVersionPut is applyUpdate's counterpart for PutOperatorVersion, with the same revision filter.
func (r *MongoRepo) applyVersionPut(ctx context.Context, objId bson.ObjectID, stored lib.Operator, version lib.OperatorVersion) (created bool, err error) {
	versions, created, err := lib.PutVersion(stored.Versions, version)
	if err != nil {
		return false, err
	}
	newest, _ := lib.NewestVersion(versions)
	set := bson.M{
		"versions":    versions,
		"dateUpdated": time.Now(),
	}
	setNewestVersion(set, newest)
	if err = r.writeIf(ctx, bson.M{"_id": objId, "version": stored.Version}, set); err != nil {
		return false, err
	}
	return created, nil
}

// DeleteOperatorVersion removes the version with the label and moves the top level to the newest
// version left. check gets the version about to be removed after the permission check and before
// the write; an error from it is returned and nothing is written.
func (r *MongoRepo) DeleteOperatorVersion(ctx context.Context, id string, label string, auth string, check func(lib.OperatorVersion) error) (err error) {
	ok, err, _ := r.perm.CheckPermissionContext(ctx, auth, PermV2InstanceTopic, id, permV2Client.Write)
	if err != nil {
		return err
	}
	if !ok {
		return lib.ErrMissingRights
	}

	objId, err := objectID(id)
	if err != nil {
		return err
	}
	stored, err := r.findStored(ctx, objId)
	if err != nil {
		return err
	}
	return r.applyVersionDelete(ctx, objId, stored, label, check)
}

// applyVersionDelete is applyVersionPut's counterpart, with the same revision filter.
func (r *MongoRepo) applyVersionDelete(ctx context.Context, objId bson.ObjectID, stored lib.Operator, label string, check func(lib.OperatorVersion) error) error {
	versions, removed, err := lib.RemoveVersion(stored.Versions, label)
	if err != nil {
		return err
	}
	// The check is not atomic with the write: a flow or pipeline created in between is not seen.
	if err = check(removed); err != nil {
		return err
	}
	newest, _ := lib.NewestVersion(versions)
	set := bson.M{
		"versions":    versions,
		"dateUpdated": time.Now(),
	}
	setNewestVersion(set, newest)
	return r.writeIf(ctx, bson.M{"_id": objId, "version": stored.Version}, set)
}

func setNewestVersion(set bson.M, newest lib.OperatorVersion) {
	set["image"] = newest.Image
	set["inputs"] = newest.Inputs
	set["outputs"] = newest.Outputs
	set["config_values"] = newest.Config
}

// findStored reads the whole document for the read-modify-write of an update.
func (r *MongoRepo) findStored(ctx context.Context, objId bson.ObjectID) (operator lib.Operator, err error) {
	if err = r.coll.FindOne(ctx, bson.M{"_id": objId}).Decode(&operator); err != nil {
		return operator, notFound(err)
	}
	return operator, nil
}

// writeIf applies set and increments the revision if the document still matches filter. A nil
// revision in filter matches a document without the field. Like the other writes it ignores the
// client's cancellation.
func (r *MongoRepo) writeIf(ctx context.Context, filter bson.M, set bson.M, unset ...string) error {
	ctx = context.WithoutCancel(ctx)
	update := bson.M{"$set": set, "$inc": bson.M{"version": 1}}
	if len(unset) > 0 {
		fields := bson.M{}
		for _, field := range unset {
			fields[field] = ""
		}
		update["$unset"] = fields
	}
	res, err := r.coll.UpdateOne(ctx, filter, update)
	if err != nil {
		return err
	}
	if res.MatchedCount > 0 {
		return nil
	}
	// No match means changed or deleted since the read; only the first is worth a retry.
	n, err := r.coll.CountDocuments(ctx, bson.M{"_id": filter["_id"]})
	if err != nil {
		return err
	}
	if n == 0 {
		return lib.ErrNotFound
	}
	return lib.ErrConflict
}

func (r *MongoRepo) All(ctx context.Context, userId string, admin bool, args map[string][]string, auth string) (response lib.OperatorResponse, err error) {
	opt := options.Find()
	limit := int64(MaxLimit)
	for arg, value := range args {
		if arg == "sort" {
			field, direction, _ := strings.Cut(value[0], ":")
			order := int64(1)
			if direction == "desc" {
				order = -1
			}

			sortFields := []string{"name"}
			if slices.Contains(sortFields, field) {
				opt.SetSort(bson.M{field: order})
			}
		}
		if arg == "limit" {
			limit, err = parseQueryInt(arg, value[0])
			if err != nil {
				return lib.OperatorResponse{}, err
			}
			if limit > MaxLimit {
				return lib.OperatorResponse{}, fmt.Errorf("%w: limit exceeds maximum of %d; use limit=0 for no limit", lib.ErrInvalidInput, MaxLimit)
			}
		}
		if arg == "offset" {
			skip, skipErr := parseQueryInt(arg, value[0])
			if skipErr != nil {
				return lib.OperatorResponse{}, skipErr
			}
			opt.SetSkip(skip)
		}
	}
	opt.SetLimit(limit)

	var req = bson.M{}
	ids := []bson.ObjectID{}
	var stringIds []string
	if !admin {
		stringIds, err, _ = r.perm.ListAccessibleResourceIdsContext(ctx, auth, PermV2InstanceTopic, permV2Client.ListOptions{}, permV2Client.Read)
		if err != nil {
			return
		}
		for _, id := range stringIds {
			objID, err := objectID(id)
			if err != nil {
				return lib.OperatorResponse{}, err
			}
			ids = append(ids, objID)
		}
		req = bson.M{
			"$or": []interface{}{
				bson.M{"_id": bson.M{"$in": ids}},
				bson.M{"userId": userId},
			}}
		if val, ok := args["search"]; ok {
			req = bson.M{
				// QuoteMeta keeps the caller's input a literal substring: an
				// unescaped value would let them run arbitrary regex on the server.
				"name": bson.M{"$regex": regexp.QuoteMeta(val[0])},
				"$or": []interface{}{
					bson.M{"_id": bson.M{"$in": ids}},
					bson.M{"userId": userId},
				}}
		}
	}
	cur, err := r.coll.Find(ctx, req, opt)
	if err != nil {
		util.Logger.Error("error on query", "error", err)
		return
	}

	response.Total, err = r.coll.CountDocuments(ctx, req)
	if err != nil {
		util.Logger.Error("error on CountDocuments", "error", err)
		return
	}
	response.Operators = make([]lib.Operator, 0)
	err = cur.All(ctx, &response.Operators)
	if err != nil {
		return lib.OperatorResponse{}, err
	}
	return
}

func (r *MongoRepo) FindOperator(ctx context.Context, id string, auth string) (operator lib.Operator, err error) {
	objID, err := objectID(id)
	if err != nil {
		return
	}
	ok, err, _ := r.perm.CheckPermissionContext(ctx, auth, PermV2InstanceTopic, id, permV2Client.Read)
	if err != nil {
		return operator, err
	}
	if !ok {
		return operator, lib.ErrMissingRights
	}
	err = r.coll.FindOne(ctx, bson.M{"_id": objID}).Decode(&operator)
	if err != nil {
		return operator, notFound(err)
	}
	return
}

// SetOperatorOwner moves the operator to owner. The permissions-v2 entry is written first, because
// ValidateOperatorPermissions gives the document's owner full rights at startup: rights without a
// matching document owner are the safe state to stop in, and a repeat completes the move. An
// operator without an entry is refused, since the reconciliation deletes such a document or it is
// being created right now. Only userId is written: dateUpdated and the revision counter stay, as
// the move is no change of content. Permissions are written back without a version check, so a
// permission edit made in between is lost.
func (r *MongoRepo) SetOperatorOwner(ctx context.Context, id string, owner string) (operator lib.Operator, err error) {
	objId, err := objectID(id)
	if err != nil {
		return operator, err
	}
	stored, err := r.findStored(ctx, objId)
	if err != nil {
		return operator, err
	}

	// Without the cancellation: a client that hangs up must not stop between the two writes.
	writeCtx := context.WithoutCancel(ctx)
	resource, err, _ := r.perm.GetResourceContext(writeCtx, permV2Client.InternalAdminToken, PermV2InstanceTopic, id)
	if err != nil {
		return operator, fmt.Errorf("read permissions of operator %s: %w", id, err)
	}
	if permissions, changed := withFullRights(resource.ResourcePermissions, owner); changed {
		if _, err, _ = r.perm.SetPermissionContext(writeCtx, permV2Client.InternalAdminToken, PermV2InstanceTopic, id, permissions); err != nil {
			return operator, fmt.Errorf("write permissions of operator %s: %w", id, err)
		}
	}

	if stored.UserId != owner {
		res, err := r.coll.UpdateOne(writeCtx, bson.M{"_id": objId}, bson.M{"$set": bson.M{"userId": owner}})
		if err != nil {
			return operator, err
		}
		if res.MatchedCount == 0 {
			return operator, lib.ErrNotFound
		}
	}
	return r.findStored(ctx, objId)
}

// withFullRights returns permissions with owner holding read, write, execute and administrate, and
// whether that differs from what was stored. Every other entry is kept as it is; the input is not
// modified.
func withFullRights(permissions permV2Client.ResourcePermissions, owner string) (permV2Client.ResourcePermissions, bool) {
	full := permV2Client.PermissionsMap{Read: true, Write: true, Execute: true, Administrate: true}
	if permissions.UserPermissions[owner] == full {
		return permissions, false
	}
	users := maps.Clone(permissions.UserPermissions)
	if users == nil {
		users = map[string]permV2Client.PermissionsMap{}
	}
	users[owner] = full
	permissions.UserPermissions = users
	return permissions, true
}

// ownerHasFullPermissions reports whether the owner already holds everything
// SetDefaultPermissions would grant, so reconciliation can skip the write.
func ownerHasFullPermissions(resource permV2Client.Resource, userId string) bool {
	p, ok := resource.ResourcePermissions.UserPermissions[userId]
	return ok && p.Read && p.Write && p.Execute && p.Administrate
}

// allOperatorOwners returns the id and owner of every operator. Reconciliation
// deletes permissions for ids it does not see, so it must see all of them — it
// therefore bypasses All and the caller-facing MaxLimit cap by construction.
// Only the two fields SetDefaultPermissions needs are read.
func (r *MongoRepo) allOperatorOwners(ctx context.Context) ([]lib.Operator, error) {
	opt := options.Find().SetProjection(bson.M{"_id": 1, "userId": 1})
	cur, err := r.coll.Find(ctx, bson.M{}, opt)
	if err != nil {
		return nil, err
	}
	operators := []lib.Operator{}
	if err = cur.All(ctx, &operators); err != nil {
		return nil, err
	}
	return operators, nil
}

// objectID parses a caller-supplied id, reporting a malformed one as invalid
// input rather than letting the driver's message reach the client.
func objectID(id string) (bson.ObjectID, error) {
	objID, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return objID, fmt.Errorf("%w: malformed operator id", lib.ErrInvalidInput)
	}
	return objID, nil
}

// notFound maps the driver's empty-result error onto the API sentinel and
// leaves every other error untouched.
func notFound(err error) error {
	if errors.Is(err, mongo.ErrNoDocuments) {
		return lib.ErrNotFound
	}
	return err
}

// parseQueryInt accepts only non-negative integers; anything else is the
// caller's mistake and must not silently fall back to a default.
func parseQueryInt(arg string, raw string) (int64, error) {
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("%w: %s must be a non-negative integer", lib.ErrInvalidInput, arg)
	}
	return v, nil
}
