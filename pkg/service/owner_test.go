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

type fakeOwnerRepo struct {
	db.OperatorRepository
	calls [][2]string
	err   error
}

func (f *fakeOwnerRepo) SetOperatorOwner(_ context.Context, id string, owner string) (lib.Operator, error) {
	f.calls = append(f.calls, [2]string{id, owner})
	return lib.Operator{UserId: owner}, f.err
}

func TestSetOperatorOwner(t *testing.T) {
	t.Run("a valid owner reaches the repository", func(t *testing.T) {
		repo := &fakeOwnerRepo{}
		got, err := (&Service{dbRepo: repo}).SetOperatorOwner(t.Context(), "op-1", "content")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.UserId != "content" || len(repo.calls) != 1 || repo.calls[0] != [2]string{"op-1", "content"} {
			t.Errorf("answer = %+v, calls = %v", got, repo.calls)
		}
	})

	for _, owner := range []string{"", " content", "content ", "  "} {
		t.Run("refused before the repository is asked: "+owner, func(t *testing.T) {
			repo := &fakeOwnerRepo{}
			_, err := (&Service{dbRepo: repo}).SetOperatorOwner(t.Context(), "op-1", owner)
			if !errors.Is(err, lib.ErrInvalidInput) {
				t.Errorf("error = %v, want ErrInvalidInput", err)
			}
			if len(repo.calls) != 0 {
				t.Errorf("the repository was asked: %v", repo.calls)
			}
		})
	}

	t.Run("the repository's error is passed on", func(t *testing.T) {
		repo := &fakeOwnerRepo{err: lib.ErrNotFound}
		_, err := (&Service{dbRepo: repo}).SetOperatorOwner(t.Context(), "op-1", "content")
		if !errors.Is(err, lib.ErrNotFound) {
			t.Errorf("error = %v, want ErrNotFound", err)
		}
	})
}
