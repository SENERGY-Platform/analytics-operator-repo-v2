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

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SENERGY-Platform/analytics-operator-repo-v2/lib"
	"github.com/SENERGY-Platform/analytics-operator-repo-v2/pkg/service"
	gin_mw "github.com/SENERGY-Platform/gin-middleware"
	"github.com/gin-gonic/gin"
)

type ownerCall struct {
	id    string
	owner string
}

func putOwnerRequest(t *testing.T, set ownerSetter, headers map[string]string, body string) *httptest.ResponseRecorder {
	t.Helper()
	engine := gin.New()
	engine.Use(gin_mw.ErrorHandler(statusCode, ", "))
	engine.PUT("/operator/:id/owner", putOperatorOwnerHandler(set))
	req := httptest.NewRequest(http.MethodPut, "/operator/65f0c0ffee0123456789abcd/owner", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	return rec
}

func TestPutOperatorOwnerHandler(t *testing.T) {
	admin := map[string]string{"X-User-Roles": "user, admin"}
	user := map[string]string{"X-User-Roles": "user"}
	moved := lib.Operator{Name: "alpha", UserId: "content"}
	tests := []struct {
		name       string
		headers    map[string]string
		body       string
		err        error
		wantStatus int
		wantCalled bool
	}{
		{"an admin moves it", admin, `{"owner":"content"}`, nil, http.StatusOK, true},
		{"a user is refused", user, `{"owner":"content"}`, nil, http.StatusForbidden, false},
		{"no roles at all is refused", nil, `{"owner":"content"}`, nil, http.StatusForbidden, false},
		{"a user with a malformed body is refused, not told about the body", user, `{"owner":`, nil, http.StatusForbidden, false},
		{"a malformed body", admin, `{"owner":`, nil, http.StatusBadRequest, false},
		{"an owner of the wrong type", admin, `{"owner":5}`, nil, http.StatusBadRequest, false},
		{"an empty owner from the service", admin, `{"owner":""}`, lib.ErrInvalidInput, http.StatusBadRequest, true},
		{"no owner field", admin, `{}`, lib.ErrInvalidInput, http.StatusBadRequest, true},
		{"an unknown id", admin, `{"owner":"content"}`, lib.ErrNotFound, http.StatusNotFound, true},
		{"a missing permissions entry", admin, `{"owner":"content"}`, errors.New("permissions-v2: 404 at http://perm:8080"), http.StatusInternalServerError, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []ownerCall
			rec := putOwnerRequest(t, func(_ context.Context, id string, owner string) (lib.Operator, error) {
				calls = append(calls, ownerCall{id, owner})
				if tc.err != nil {
					return lib.Operator{}, tc.err
				}
				return moved, nil
			}, tc.headers, tc.body)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if (len(calls) > 0) != tc.wantCalled {
				t.Errorf("service calls = %v, want called: %v", calls, tc.wantCalled)
			}
			if tc.wantStatus != http.StatusOK {
				if strings.Contains(rec.Body.String(), "perm:8080") {
					t.Errorf("body %q leaks the internal error", rec.Body.String())
				}
				return
			}
			if want := (ownerCall{"65f0c0ffee0123456789abcd", "content"}); !slices.Equal(calls, []ownerCall{want}) {
				t.Errorf("service calls = %v, want %v", calls, want)
			}
			var got lib.Operator
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode %q: %v", rec.Body.String(), err)
			}
			if got.Name != "alpha" || got.UserId != "content" {
				t.Errorf("body = %+v, want the operator the service returned", got)
			}
		})
	}
}

func TestPutOperatorOwnerHandlerReadsTheAdminRoleFromTheToken(t *testing.T) {
	adminToken := "Bearer " + unsignedToken(t, map[string]any{"sub": "u", "realm_access": map[string]any{"roles": []string{"admin"}}})
	userToken := "Bearer " + unsignedToken(t, map[string]any{"sub": "u", "realm_access": map[string]any{"roles": []string{"user"}}})
	set := func(context.Context, string, string) (lib.Operator, error) { return lib.Operator{}, nil }

	if rec := putOwnerRequest(t, set, map[string]string{HeaderAuthorization: adminToken}, `{"owner":"content"}`); rec.Code != http.StatusOK {
		t.Errorf("admin token: status = %d, want 200", rec.Code)
	}
	if rec := putOwnerRequest(t, set, map[string]string{HeaderAuthorization: userToken}, `{"owner":"content"}`); rec.Code != http.StatusForbidden {
		t.Errorf("user token: status = %d, want 403", rec.Code)
	}
}

// TestOwnerRouteInTheRealRouter drives the engine New builds, with a service that has no database:
// the refusals below all come before the service is asked, so a nil repository would panic if one
// of them got through.
func TestOwnerRouteInTheRealRouter(t *testing.T) {
	engine, err := New(t.Context(), service.Service{}, "", "")
	if err != nil {
		t.Fatalf("build handler: %v", err)
	}
	do := func(method string, headers map[string]string, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/operator/65f0c0ffee0123456789abcd/owner", strings.NewReader(body))
		req.Header.Set("X-UserId", "user-a")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		return rec
	}

	t.Run("a non-admin is refused with 403", func(t *testing.T) {
		rec := do(http.MethodPut, map[string]string{"X-User-Roles": "user"}, `{"owner":"content"}`)
		if rec.Code != http.StatusForbidden {
			t.Errorf("status = %d, want 403 (body %q)", rec.Code, rec.Body.String())
		}
	})
	t.Run("an admin with an empty owner is refused with 400", func(t *testing.T) {
		rec := do(http.MethodPut, map[string]string{"X-User-Roles": "user, admin"}, `{"owner":""}`)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400 (body %q)", rec.Code, rec.Body.String())
		}
	})
	t.Run("an admin with surrounding whitespace is refused with 400", func(t *testing.T) {
		rec := do(http.MethodPut, map[string]string{"X-User-Roles": "user, admin"}, `{"owner":" content"}`)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400 (body %q)", rec.Code, rec.Body.String())
		}
	})
	t.Run("a GET answers 405, which tells a probe the route exists", func(t *testing.T) {
		rec := do(http.MethodGet, nil, "")
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("status = %d, want 405 (body %q)", rec.Code, rec.Body.String())
		}
	})
	t.Run("a path no route has still answers 404", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/nothing/here", nil)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", rec.Code)
		}
	})
}

func TestOwnerRouteIsRegistered(t *testing.T) {
	engine := gin.New()
	if _, err := routesAuth.Set(service.Service{}, engine.Group("")); err != nil {
		t.Fatalf("set routes: %v", err)
	}
	if !slices.ContainsFunc(engine.Routes(), func(r gin.RouteInfo) bool {
		return r.Method == http.MethodPut && r.Path == "/operator/:id/owner"
	}) {
		t.Errorf("PUT /operator/:id/owner is not registered: %v", engine.Routes())
	}
}

// TestIntegrationOwnerMoveOverHTTP walks the move through the whole stack: the caller's own rights
// do not matter, the new owner gains access, the old one keeps it, and a GET still reads the
// operator unchanged apart from the owner.
func TestIntegrationOwnerMoveOverHTTP(t *testing.T) {
	engine := testEngine(t)
	createOperators(t, engine, "alpha")
	id := getOperators(t, engine, "/operator", "user-a").Operators[0].Id.Hex()
	if rec := send(t, engine, http.MethodPut, "/operator/"+id+"/versions/v1.0.0", `{"image":"img:1"}`, "user-a"); rec.Code != http.StatusCreated {
		t.Fatalf("put version = %d, want 201 (body %q)", rec.Code, rec.Body.String())
	}
	readBefore := get(t, engine, "/operator/"+id, "user-a")
	var before lib.Operator
	if err := json.Unmarshal(readBefore.Body.Bytes(), &before); err != nil {
		t.Fatalf("decode %q: %v", readBefore.Body.String(), err)
	}

	move := func(roles string, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, "/operator/"+id+"/owner", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-UserId", "content-admin")
		req.Header.Set("X-User-Roles", roles)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		return rec
	}

	if rec := move("user", `{"owner":"content"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin = %d, want 403 (body %q)", rec.Code, rec.Body.String())
	}
	if rec := get(t, engine, "/operator/"+id, "content"); rec.Code != http.StatusForbidden {
		t.Fatalf("content before the move = %d, want 403", rec.Code)
	}

	rec := move("user, admin", `{"owner":"content"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	var answer lib.Operator
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}

	read := get(t, engine, "/operator/"+id, "content")
	if read.Code != http.StatusOK {
		t.Fatalf("content after the move = %d, want 200 (body %q)", read.Code, read.Body.String())
	}
	var after lib.Operator
	if err := json.Unmarshal(read.Body.Bytes(), &after); err != nil {
		t.Fatalf("decode %q: %v", read.Body.String(), err)
	}
	if after.UserId != "content" || answer.UserId != "content" {
		t.Errorf("userId = %q in the read and %q in the answer, want content", after.UserId, answer.UserId)
	}
	before.UserId = "content"
	if !reflect.DeepEqual(after, before) {
		t.Errorf("operator after = %+v, want the one before with only the owner changed: %+v", after, before)
	}
	if !reflect.DeepEqual(answer, after) {
		t.Errorf("answer = %+v, want what GET returns: %+v", answer, after)
	}
	if rec := get(t, engine, "/operator/"+id, "user-a"); rec.Code != http.StatusOK {
		t.Errorf("previous owner = %d, want 200: its rights stay", rec.Code)
	}

	if rec := move("user, admin", `{"owner":"content"}`); rec.Code != http.StatusOK {
		t.Errorf("repeat = %d, want 200", rec.Code)
	}
	if rec := move("user, admin", `{"owner":""}`); rec.Code != http.StatusBadRequest {
		t.Errorf("empty owner = %d, want 400", rec.Code)
	}
	req := httptest.NewRequest(http.MethodPut, "/operator/65f0c0ffee0123456789abcd/owner", strings.NewReader(`{"owner":"content"}`))
	req.Header.Set("X-UserId", "content-admin")
	req.Header.Set("X-User-Roles", "user, admin")
	unknown := httptest.NewRecorder()
	engine.ServeHTTP(unknown, req)
	if unknown.Code != http.StatusNotFound {
		t.Errorf("unknown id = %d, want 404 (body %q)", unknown.Code, unknown.Body.String())
	}
}
