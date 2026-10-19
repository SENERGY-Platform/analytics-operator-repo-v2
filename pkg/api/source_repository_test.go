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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SENERGY-Platform/analytics-operator-repo-v2/lib"
)

func TestPutOperatorHandlerPassesTheSourceRepositoryOn(t *testing.T) {
	var got lib.Operator
	rec := putOperatorRequest(t, func(_ context.Context, operator lib.Operator, _ string) (string, error) {
		got = operator
		return "65f0c0ffee0123456789abcd", nil
	}, `{"name":"alpha","source_repository":"SENERGY-Platform/automatic_heating"}`)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body %q)", rec.Code, rec.Body.String())
	}
	if got.SourceRepository == nil || *got.SourceRepository != "SENERGY-Platform/automatic_heating" {
		t.Errorf("service got source repository %v, want SENERGY-Platform/automatic_heating", got.SourceRepository)
	}
}

// TestPostOperatorKeepsAbsentFromEmpty checks what the update handler hands the service: a body
// without the field is nil, which leaves the stored value alone, and "" is a value that clears it.
func TestPostOperatorKeepsAbsentFromEmpty(t *testing.T) {
	for _, tc := range []struct {
		name  string
		body  string
		given bool
		want  string
	}{
		{"absent", `{"name":"alpha"}`, false, ""},
		{"empty", `{"name":"alpha","source_repository":""}`, true, ""},
		{"a value", `{"name":"alpha","source_repository":"o/r"}`, true, "o/r"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var op lib.Operator
			if err := json.Unmarshal([]byte(tc.body), &op); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if (op.SourceRepository != nil) != tc.given {
				t.Fatalf("source repository = %v, want given = %v", op.SourceRepository, tc.given)
			}
			if tc.given && *op.SourceRepository != tc.want {
				t.Errorf("source repository = %q, want %q", *op.SourceRepository, tc.want)
			}
		})
	}
}

func operatorOf(t *testing.T, body []byte) lib.Operator {
	t.Helper()
	var op lib.Operator
	if err := json.Unmarshal(body, &op); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	return op
}

// TestIntegrationSourceRepositoryOverHTTP walks the field through create, read, listing and
// update, and checks that a malformed value is refused on both writes without changing anything.
func TestIntegrationSourceRepositoryOverHTTP(t *testing.T) {
	engine := testEngine(t)
	const repository = "SENERGY-Platform/automatic_heating"

	rec := send(t, engine, http.MethodPut, "/operator/", `{"name":"alpha","source_repository":"`+repository+`"}`, "user-a")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d, want 201 (body %q)", rec.Code, rec.Body.String())
	}
	var created lib.OperatorCreateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	id := created.Id

	read := func() lib.Operator {
		t.Helper()
		rec := get(t, engine, "/operator/"+id, "user-a")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET = %d, want 200 (body %q)", rec.Code, rec.Body.String())
		}
		return operatorOf(t, rec.Body.Bytes())
	}
	listed := func() string {
		t.Helper()
		ops := getOperators(t, engine, "/operator", "user-a").Operators
		if len(ops) != 1 {
			t.Fatalf("listed %d operators, want 1", len(ops))
		}
		if ops[0].SourceRepository == nil {
			return "-"
		}
		return *ops[0].SourceRepository
	}
	update := func(body string) *httptest.ResponseRecorder {
		return send(t, engine, http.MethodPost, "/operator/"+id, body, "user-a")
	}

	readSource := func() string {
		t.Helper()
		if op := read(); op.SourceRepository != nil {
			return *op.SourceRepository
		}
		return "-"
	}

	if got := readSource(); got != repository {
		t.Errorf("read after create = %q, want %q", got, repository)
	}
	if got := listed(); got != repository {
		t.Errorf("listing after create = %q, want %q", got, repository)
	}

	if rec := update(`{"name":"alpha","source_repository":"SENERGY-Platform/other"}`); rec.Code != http.StatusOK {
		t.Fatalf("change = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if got := readSource(); got != "SENERGY-Platform/other" {
		t.Errorf("read after change = %q, want SENERGY-Platform/other", got)
	}

	// The web-ui does not know the field and edits without it.
	if rec := update(`{"name":"alpha renamed"}`); rec.Code != http.StatusOK {
		t.Fatalf("update without the field = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if got := readSource(); got != "SENERGY-Platform/other" {
		t.Errorf("read after an update without the field = %q, want it unchanged", got)
	}
	if got := listed(); got != "SENERGY-Platform/other" {
		t.Errorf("listing after an update without the field = %q, want it unchanged", got)
	}

	for _, bad := range []string{"not-a-repo", "SENERGY-Platform/..", "https://github.com/SENERGY-Platform/other", "-x/y"} {
		if rec := update(`{"name":"alpha","source_repository":"` + bad + `"}`); rec.Code != http.StatusBadRequest {
			t.Errorf("update with %q = %d, want 400 (body %q)", bad, rec.Code, rec.Body.String())
		}
		if rec := send(t, engine, http.MethodPut, "/operator/", `{"name":"bravo","source_repository":"`+bad+`"}`, "user-a"); rec.Code != http.StatusBadRequest {
			t.Errorf("create with %q = %d, want 400 (body %q)", bad, rec.Code, rec.Body.String())
		}
	}
	if got := readSource(); got != "SENERGY-Platform/other" {
		t.Errorf("read after refused updates = %q, want it unchanged", got)
	}
	if n := len(getOperators(t, engine, "/operator", "user-a").Operators); n != 1 {
		t.Errorf("%d operators after refused creates, want 1", n)
	}

	if rec := update(`{"name":"alpha","source_repository":""}`); rec.Code != http.StatusOK {
		t.Fatalf("clear = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if got := readSource(); got != "-" {
		t.Errorf("read after clear = %q, want the field absent", got)
	}
	if got := listed(); got != "-" {
		t.Errorf("listing after clear = %q, want the field absent", got)
	}
	if body := get(t, engine, "/operator/"+id, "user-a").Body.String(); strings.Contains(body, "source_repository") {
		t.Errorf("body after clear = %q, want the field omitted", body)
	}

	// Versions stay out of it: a version write leaves the source repository alone.
	if rec := update(`{"name":"alpha","source_repository":"` + repository + `"}`); rec.Code != http.StatusOK {
		t.Fatalf("set again = %d, want 200", rec.Code)
	}
	if rec := send(t, engine, http.MethodPut, "/operator/"+id+"/versions/v1.0.0", `{"image":"img:1"}`, "user-a"); rec.Code != http.StatusCreated {
		t.Fatalf("put version = %d, want 201 (body %q)", rec.Code, rec.Body.String())
	}
	if got := readSource(); got != repository {
		t.Errorf("read after a version put = %q, want %q", got, repository)
	}
}
