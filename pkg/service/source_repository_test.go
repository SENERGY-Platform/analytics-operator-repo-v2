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

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/SENERGY-Platform/analytics-operator-repo-v2/lib"
	"github.com/SENERGY-Platform/analytics-operator-repo-v2/pkg/db"
)

// writeRecorder records what reaches the database layer on create and update.
type writeRecorder struct {
	db.OperatorRepository
	inserted []lib.Operator
	updated  []lib.Operator
}

func (f *writeRecorder) InsertOperator(_ context.Context, operator lib.Operator) (string, error) {
	f.inserted = append(f.inserted, operator)
	return "id", nil
}

func (f *writeRecorder) UpdateOperator(_ context.Context, _ string, operator lib.Operator, _ string) error {
	f.updated = append(f.updated, operator)
	return nil
}

func ptr(s string) *string { return &s }

func samePointer(a, b *string) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func TestSourceRepositoryIsValidatedOnCreateAndUpdate(t *testing.T) {
	tests := []struct {
		name       string
		repository *string
		valid      bool
	}{
		{"not given", nil, true},
		{"empty clears it", ptr(""), true},
		{"owner and repository", ptr("SENERGY-Platform/automatic_heating"), true},
		{"an url", ptr("https://github.com/SENERGY-Platform/automatic_heating"), false},
		{"no repository", ptr("SENERGY-Platform"), false},
		{"a dot as repository", ptr("SENERGY-Platform/.."), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := &writeRecorder{}
			srv := &Service{dbRepo: rec}
			op := lib.Operator{Name: "alpha", SourceRepository: tc.repository}

			_, createErr := srv.CreateOperator(t.Context(), op, "user-a")
			updateErr := srv.UpdateOperator(t.Context(), "id", op, "token")

			if tc.valid {
				if createErr != nil || updateErr != nil {
					t.Fatalf("create = %v, update = %v, want both to pass", createErr, updateErr)
				}
				if len(rec.inserted) != 1 || !samePointer(rec.inserted[0].SourceRepository, tc.repository) {
					t.Errorf("inserted = %v, want one operator with the source repository as given", rec.inserted)
				}
				if len(rec.updated) != 1 || !samePointer(rec.updated[0].SourceRepository, tc.repository) {
					t.Errorf("updated = %v, want one operator with the source repository as given", rec.updated)
				}
				return
			}
			if !errors.Is(createErr, lib.ErrInvalidInput) || !errors.Is(updateErr, lib.ErrInvalidInput) {
				t.Errorf("create = %v, update = %v, want ErrInvalidInput from both", createErr, updateErr)
			}
			if len(rec.inserted) != 0 || len(rec.updated) != 0 {
				t.Errorf("an invalid value reached the database: inserted %v, updated %v", rec.inserted, rec.updated)
			}
		})
	}
}
