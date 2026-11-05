/*
 * Copyright 2026 InfAI (CC SES)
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
	"errors"
	"reflect"
	"testing"

	"github.com/SENERGY-Platform/analytics-operator-repo-v2/lib"
	permV2Client "github.com/SENERGY-Platform/permissions-v2/pkg/client"
	permV2Model "github.com/SENERGY-Platform/permissions-v2/pkg/model"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// rawOperator reads the document as stored, without a permission check.
func rawOperator(t *testing.T, repo *MongoRepo, id string) lib.Operator {
	t.Helper()
	objId, err := objectID(id)
	if err != nil {
		t.Fatalf("object id: %v", err)
	}
	op, err := repo.findStored(t.Context(), objId)
	if err != nil {
		t.Fatalf("read stored %s: %v", id, err)
	}
	return op
}

func resourceOf(t *testing.T, repo *MongoRepo, id string) permV2Client.Resource {
	t.Helper()
	resource, err, _ := repo.perm.GetResource(permV2Client.InternalAdminToken, PermV2InstanceTopic, id)
	if err != nil {
		t.Fatalf("read permissions of %s: %v", id, err)
	}
	return resource
}

// operatorWithSharing inserts an operator owned by user-a with two versions and extra entries in
// permissions-v2 that a move has to keep.
func operatorWithSharing(t *testing.T) (*MongoRepo, string) {
	t.Helper()
	repo, coll := testRepo(t)
	insert(t, repo, "user-a", "alpha")
	id := idOf(t, coll, "alpha")
	for _, v := range []lib.OperatorVersion{versionOf("v1.0.0", "img:1"), versionOf("v1.1.0", "img:2")} {
		if _, err := repo.PutOperatorVersion(t.Context(), id, v, userToken(t, "user-a")); err != nil {
			t.Fatalf("put version %s: %v", v.Version, err)
		}
	}
	resource := resourceOf(t, repo, id)
	permissions := resource.ResourcePermissions
	if permissions.GroupPermissions == nil {
		permissions.GroupPermissions = map[string]permV2Client.PermissionsMap{}
	}
	if permissions.RolePermissions == nil {
		permissions.RolePermissions = map[string]permV2Model.PermissionsMap{}
	}
	permissions.UserPermissions["user-b"] = permV2Client.PermissionsMap{Read: true}
	permissions.GroupPermissions["group-1"] = permV2Client.PermissionsMap{Read: true, Execute: true}
	permissions.RolePermissions["viewer"] = permV2Model.PermissionsMap{Read: true}
	if _, err, _ := repo.perm.SetPermission(permV2Client.InternalAdminToken, PermV2InstanceTopic, id, permissions); err != nil {
		t.Fatalf("add permission entries: %v", err)
	}
	return repo, id
}

func TestIntegrationSetOperatorOwner(t *testing.T) {
	repo, id := operatorWithSharing(t)
	before := rawOperator(t, repo, id)
	permsBefore := resourceOf(t, repo, id).ResourcePermissions

	got, err := repo.SetOperatorOwner(t.Context(), id, "content")
	if err != nil {
		t.Fatalf("SetOperatorOwner: %v", err)
	}

	t.Run("the document owner changes and nothing else", func(t *testing.T) {
		after := rawOperator(t, repo, id)
		if after.UserId != "content" {
			t.Errorf("userId = %q, want content", after.UserId)
		}
		// Revision, dateUpdated, dateCreated, versions and the top level are all part of this.
		want := before
		want.UserId = "content"
		if !reflect.DeepEqual(after, want) {
			t.Errorf("stored operator = %+v, want the old one with only the owner changed: %+v", after, want)
		}
		if !reflect.DeepEqual(got, after) {
			t.Errorf("answer = %+v, want the stored operator %+v", got, after)
		}
	})

	t.Run("the new owner has full rights and every other entry stays", func(t *testing.T) {
		now := resourceOf(t, repo, id).ResourcePermissions
		want := permsBefore
		want.UserPermissions = map[string]permV2Client.PermissionsMap{}
		for k, v := range permsBefore.UserPermissions {
			want.UserPermissions[k] = v
		}
		want.UserPermissions["content"] = full()
		if !reflect.DeepEqual(now, want) {
			t.Errorf("permissions = %+v, want %+v", now, want)
		}
		if now.UserPermissions["user-b"] != (permV2Client.PermissionsMap{Read: true}) {
			t.Errorf("user-b = %+v, want read only as before", now.UserPermissions["user-b"])
		}
		if now.UserPermissions["user-a"] != full() {
			t.Errorf("the previous owner lost rights: %+v", now.UserPermissions["user-a"])
		}
	})

	t.Run("the new owner can use the operator", func(t *testing.T) {
		if _, err := repo.PutOperatorVersion(t.Context(), id, versionOf("v1.2.0", "img:3"), userToken(t, "content")); err != nil {
			t.Errorf("a write by the new owner: %v", err)
		}
	})
}

func TestIntegrationSetOperatorOwnerCompletesPartialRights(t *testing.T) {
	repo, id := operatorWithSharing(t)

	// user-b holds read only, and the move raises it.
	if _, err := repo.SetOperatorOwner(t.Context(), id, "user-b"); err != nil {
		t.Fatalf("SetOperatorOwner: %v", err)
	}
	if got := resourceOf(t, repo, id).UserPermissions["user-b"]; got != full() {
		t.Errorf("user-b = %+v, want full rights", got)
	}
	if got := rawOperator(t, repo, id).UserId; got != "user-b" {
		t.Errorf("userId = %q, want user-b", got)
	}
}

func TestIntegrationSetOperatorOwnerRepeats(t *testing.T) {
	t.Run("a repeat changes nothing", func(t *testing.T) {
		repo, id := operatorWithSharing(t)
		first, err := repo.SetOperatorOwner(t.Context(), id, "content")
		if err != nil {
			t.Fatalf("first: %v", err)
		}
		permsAfterFirst := resourceOf(t, repo, id).ResourcePermissions
		second, err := repo.SetOperatorOwner(t.Context(), id, "content")
		if err != nil {
			t.Fatalf("second: %v", err)
		}
		if !reflect.DeepEqual(first, second) {
			t.Errorf("second answer = %+v, want %+v", second, first)
		}
		if got := resourceOf(t, repo, id).ResourcePermissions; !reflect.DeepEqual(got, permsAfterFirst) {
			t.Errorf("permissions after the repeat = %+v, want %+v", got, permsAfterFirst)
		}
	})

	t.Run("a repeat completes a move that stopped after the rights", func(t *testing.T) {
		repo, id := operatorWithSharing(t)
		// What a failed document write leaves behind: rights for the new owner, old document owner.
		permissions := resourceOf(t, repo, id).ResourcePermissions
		permissions.UserPermissions["content"] = full()
		if _, err, _ := repo.perm.SetPermission(permV2Client.InternalAdminToken, PermV2InstanceTopic, id, permissions); err != nil {
			t.Fatalf("write half of the move: %v", err)
		}
		if got := rawOperator(t, repo, id).UserId; got != "user-a" {
			t.Fatalf("precondition: userId = %q, want user-a", got)
		}

		got, err := repo.SetOperatorOwner(t.Context(), id, "content")
		if err != nil {
			t.Fatalf("SetOperatorOwner: %v", err)
		}
		if got.UserId != "content" || rawOperator(t, repo, id).UserId != "content" {
			t.Errorf("userId = %q, want content", got.UserId)
		}
	})
}

func TestIntegrationSetOperatorOwnerRefusals(t *testing.T) {
	t.Run("an unknown id is a 404", func(t *testing.T) {
		repo, _ := testRepo(t)
		_, err := repo.SetOperatorOwner(t.Context(), bson.NewObjectID().Hex(), "content")
		if !errors.Is(err, lib.ErrNotFound) {
			t.Errorf("error = %v, want ErrNotFound", err)
		}
	})

	t.Run("a malformed id is invalid input", func(t *testing.T) {
		repo, _ := testRepo(t)
		_, err := repo.SetOperatorOwner(t.Context(), "not-an-id", "content")
		if !errors.Is(err, lib.ErrInvalidInput) {
			t.Errorf("error = %v, want ErrInvalidInput", err)
		}
	})

	t.Run("no permissions entry fails and writes nothing", func(t *testing.T) {
		repo, id := operatorWithSharing(t)
		before := rawOperator(t, repo, id)
		if err, _ := repo.perm.RemoveResource(permV2Client.InternalAdminToken, PermV2InstanceTopic, id); err != nil {
			t.Fatalf("remove the entry: %v", err)
		}

		_, err := repo.SetOperatorOwner(t.Context(), id, "content")

		if err == nil {
			t.Fatal("no error without a permissions entry")
		}
		for _, sentinel := range []error{lib.ErrNotFound, lib.ErrInvalidInput, lib.ErrMissingRights, lib.ErrConflict} {
			if errors.Is(err, sentinel) {
				t.Errorf("error %v maps to %v, want an internal error", err, sentinel)
			}
		}
		if after := rawOperator(t, repo, id); !reflect.DeepEqual(after, before) {
			t.Errorf("the document changed: %+v, want %+v", after, before)
		}
		if _, err, _ := repo.perm.GetResource(permV2Client.InternalAdminToken, PermV2InstanceTopic, id); err == nil {
			t.Error("an entry was created although there was none")
		}
	})
}
