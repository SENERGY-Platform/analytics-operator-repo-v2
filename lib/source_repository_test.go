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

package lib

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestValidateSourceRepository(t *testing.T) {
	tests := []struct {
		repository string
		valid      bool
	}{
		{"", true},
		{"SENERGY-Platform/automatic_heating", true},
		{"a/b", true},
		{"o1/repo.name-1_x", true},
		{strings.Repeat("a", 39) + "/r", true},
		{"o/" + strings.Repeat("r", 100), true},
		{strings.Repeat("a", 40) + "/r", false},
		{"o/" + strings.Repeat("r", 101), false},
		{"owner", false},
		{"owner/", false},
		{"/repo", false},
		{"-owner/repo", false},
		{"owner/repo/extra", false},
		{"owner/repo\n", false},
		{"owner/.", false},
		{"owner/..", false},
		{"owner/.github", true},
		{"owner/..x", true},
		{"owner/a.", true},
		{" owner/repo", false},
		{"owner/re po", false},
		{"owner/repo ", false},
		{"own_er/repo", false},
		{"https://github.com/owner/repo", false},
		{"github.com/owner/repo", false},
	}
	for _, tc := range tests {
		t.Run(tc.repository, func(t *testing.T) {
			err := ValidateSourceRepository(tc.repository)
			if tc.valid && err != nil {
				t.Errorf("err = %v, want valid", err)
			}
			if !tc.valid && !errors.Is(err, ErrInvalidInput) {
				t.Errorf("err = %v, want ErrInvalidInput", err)
			}
		})
	}
}

// TestSourceRepositoryFieldNames pins the names clients and stored documents use, and that an
// unset value stays out of both.
func TestSourceRepositoryFieldNames(t *testing.T) {
	repository := "SENERGY-Platform/automatic_heating"
	set := Operator{Name: "alpha", SourceRepository: &repository}

	raw, err := json.Marshal(set)
	if err != nil {
		t.Fatalf("marshal json: %v", err)
	}
	var asJSON map[string]any
	if err = json.Unmarshal(raw, &asJSON); err != nil {
		t.Fatalf("decode json: %v", err)
	}
	if asJSON["source_repository"] != "SENERGY-Platform/automatic_heating" {
		t.Errorf("json = %s, want source_repository set", raw)
	}

	doc, err := bson.Marshal(set)
	if err != nil {
		t.Fatalf("marshal bson: %v", err)
	}
	var asBSON bson.M
	if err = bson.Unmarshal(doc, &asBSON); err != nil {
		t.Fatalf("decode bson: %v", err)
	}
	if asBSON["source_repository"] != "SENERGY-Platform/automatic_heating" {
		t.Errorf("bson = %v, want source_repository set", asBSON)
	}

	raw, _ = json.Marshal(Operator{Name: "alpha"})
	if strings.Contains(string(raw), "source_repository") {
		t.Errorf("json = %s, want the unset field omitted", raw)
	}
	doc, _ = bson.Marshal(Operator{Name: "alpha"})
	asBSON = bson.M{}
	if err = bson.Unmarshal(doc, &asBSON); err != nil {
		t.Fatalf("decode bson: %v", err)
	}
	if _, ok := asBSON["source_repository"]; ok {
		t.Errorf("bson = %v, want the unset field omitted", asBSON)
	}
}
