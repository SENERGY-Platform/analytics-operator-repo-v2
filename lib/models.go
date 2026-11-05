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

package lib

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type OperatorResponse struct {
	Operators []Operator `json:"operators"`
	Total     int64      `json:"totalCount"`
}

// OperatorCreateResponse is the body of the answer to PUT /operator/.
type OperatorCreateResponse struct {
	Id string `json:"_id"`
}

// OwnerCommand is the body of PUT /operator/{id}/owner.
type OwnerCommand struct {
	Owner string `json:"owner"`
}

type Operator struct {
	Id             *bson.ObjectID    `bson:"_id,omitempty" json:"_id,omitempty"`
	Name           string            `json:"name,omitempty" binding:"required"`
	Image          string            `json:"image,omitempty"`
	Description    string            `json:"description,omitempty"`
	DeploymentType string            `bson:"deploymentType" json:"deploymentType,omitempty"`
	Cost           *int64            `json:"cost,omitempty"`
	UserId         string            `bson:"userId" json:"userId,omitempty"`
	Pub            bool              `json:"pub,omitempty"`
	Config         []Value           `bson:"config_values" json:"config_values,omitempty"`
	Inputs         []Value           `json:"inputs,omitempty"`
	Outputs        []Value           `json:"outputs,omitempty"`
	Version        *int64            `bson:"version" json:"version,omitempty"`
	Versions       []OperatorVersion `bson:"versions,omitempty" json:"versions,omitempty"`
	DateCreated    time.Time         `bson:"dateCreated,omitempty" json:"dateCreated,omitempty"`
	DateUpdated    time.Time         `bson:"dateUpdated,omitempty" json:"dateUpdated,omitempty"`
	// SourceRepository is the GitHub repository, owner/repo, a registration job derives versions from.
	// On update, an absent field leaves the stored value alone and "" clears it.
	SourceRepository *string `bson:"source_repository,omitempty" json:"source_repository,omitempty"`
}

// OperatorVersion is one release of an operator. Operator.Version stays the revision counter
// of the document; Version here is the label, vMAJOR.MINOR.PATCH.
type OperatorVersion struct {
	Version    string  `bson:"version" json:"version"`
	Image      string  `bson:"image" json:"image"`
	Inputs     []Value `bson:"inputs" json:"inputs"`
	Outputs    []Value `bson:"outputs" json:"outputs"`
	Config     []Value `bson:"config_values" json:"config_values"`
	Deprecated bool    `bson:"deprecated" json:"deprecated"`
}

type Value struct {
	Name string `json:"name"`
	Type string `json:"type"`
}
