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
	"errors"
	"testing"
)

func TestValidateOwner(t *testing.T) {
	tests := []struct {
		name    string
		owner   string
		wantErr bool
	}{
		{"a user id", "8fbd0e8a-1111-2222-3333-444444444444", false},
		{"empty", "", true},
		{"only whitespace", "  ", true},
		{"leading space", " user-a", true},
		{"trailing space", "user-a ", true},
		{"trailing newline", "user-a\n", true},
		{"inner space is the caller's business", "user a", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateOwner(tc.owner)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidateOwner(%q) = %v, want error: %v", tc.owner, err, tc.wantErr)
			}
			if err != nil && !errors.Is(err, ErrInvalidInput) {
				t.Errorf("error = %v, want ErrInvalidInput", err)
			}
		})
	}
}
