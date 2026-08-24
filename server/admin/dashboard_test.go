package admin

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"server/database"
	"strings"
	"testing"
	"time"
)

func TestFormatGigabytes(t *testing.T) {
	tests := []struct {
		name  string
		bytes uint64
		want  string
	}{
		{name: "zero", bytes: 0, want: "0.000 GB"},
		{name: "partial gigabyte", bytes: 24_440_474, want: "0.024 GB"},
		{name: "one gigabyte", bytes: 1_000_000_000, want: "1.000 GB"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := formatGigabytes(test.bytes); got != test.want {
				t.Fatalf("formatGigabytes(%d) = %q, want %q", test.bytes, got, test.want)
			}
		})
	}
}

func TestHandleNodeNameUpdate(t *testing.T) {
	tests := []struct {
		name           string
		method         string
		header         string
		body           string
		updateError    error
		wantStatus     int
		wantID         string
		wantName       string
		wantUpdateCall bool
	}{
		{
			name: "updates unicode name", method: http.MethodPost, header: "update-node-name",
			body:       `{"node_id":" node-1 ","name":"家里的 Mac"}`,
			wantStatus: http.StatusOK, wantID: "node-1", wantName: "家里的 Mac", wantUpdateCall: true,
		},
		{
			name: "allows empty name", method: http.MethodPost, header: "update-node-name",
			body:       `{"node_id":"node-1","name":""}`,
			wantStatus: http.StatusOK, wantID: "node-1", wantName: "", wantUpdateCall: true,
		},
		{
			name: "rejects missing action header", method: http.MethodPost,
			body:       `{"node_id":"node-1","name":"test"}`,
			wantStatus: http.StatusForbidden,
		},
		{
			name: "allows max-length unicode name", method: http.MethodPost, header: "update-node-name",
			body:       `{"node_id":"node-1","name":"` + strings.Repeat("😀", maxNodeNameLength) + `"}`,
			wantStatus: http.StatusOK, wantID: "node-1", wantName: strings.Repeat("😀", maxNodeNameLength), wantUpdateCall: true,
		},
		{
			name: "rejects long unicode name", method: http.MethodPost, header: "update-node-name",
			body:       `{"node_id":"node-1","name":"` + strings.Repeat("😀", maxNodeNameLength+1) + `"}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "rejects postgres null character", method: http.MethodPost, header: "update-node-name",
			body:       `{"node_id":"node-1","name":"bad\u0000name"}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "reports missing node", method: http.MethodPost, header: "update-node-name",
			body: `{"node_id":"missing","name":"test"}`, updateError: database.ErrNodeNotFound,
			wantStatus: http.StatusNotFound, wantID: "missing", wantName: "test", wantUpdateCall: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(test.method, "/admin/nodes/name", bytes.NewBufferString(test.body))
			request.Header.Set("X-Turbo-Admin-Action", test.header)
			response := httptest.NewRecorder()
			called := false
			handleNodeNameUpdate(response, request, func(id string, name string) error {
				called = true
				if id != test.wantID || name != test.wantName {
					t.Fatalf("update called with (%q, %q), want (%q, %q)", id, name, test.wantID, test.wantName)
				}
				return test.updateError
			})

			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body: %s", response.Code, test.wantStatus, response.Body.String())
			}
			if called != test.wantUpdateCall {
				t.Fatalf("update called = %v, want %v", called, test.wantUpdateCall)
			}
			var body map[string]any
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatalf("response is not JSON: %v", err)
			}
		})
	}
}

func TestHandleNodeNameUpdateDoesNotExposeDatabaseError(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/admin/nodes/name", strings.NewReader(`{"node_id":"node-1","name":"test"}`))
	request.Header.Set("X-Turbo-Admin-Action", "update-node-name")
	response := httptest.NewRecorder()

	handleNodeNameUpdate(response, request, func(string, string) error {
		return errors.New("database connection contains secret")
	})

	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusInternalServerError)
	}
	if strings.Contains(response.Body.String(), "secret") {
		t.Fatalf("response exposed internal error: %s", response.Body.String())
	}
}

func TestHandleNodeDelete(t *testing.T) {
	tests := []struct {
		name           string
		header         string
		body           string
		deleteError    error
		wantStatus     int
		wantID         string
		wantDeleteCall bool
	}{
		{
			name: "deletes inactive node", header: "delete-node", body: `{"node_id":" node-old "}`,
			wantStatus: http.StatusOK, wantID: "node-old", wantDeleteCall: true,
		},
		{
			name: "rejects missing action header", body: `{"node_id":"node-old"}`,
			wantStatus: http.StatusForbidden,
		},
		{
			name: "rejects empty node id", header: "delete-node", body: `{"node_id":" "}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "rejects active or missing node", header: "delete-node", body: `{"node_id":"node-active"}`,
			deleteError: database.ErrNodeNotDeletable, wantStatus: http.StatusConflict,
			wantID: "node-active", wantDeleteCall: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/admin/nodes/delete", strings.NewReader(test.body))
			request.Header.Set("X-Turbo-Admin-Action", test.header)
			response := httptest.NewRecorder()
			called := false

			handleNodeDelete(response, request, func(id string) error {
				called = true
				if id != test.wantID {
					t.Fatalf("delete called with %q, want %q", id, test.wantID)
				}
				return test.deleteError
			})

			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body: %s", response.Code, test.wantStatus, response.Body.String())
			}
			if called != test.wantDeleteCall {
				t.Fatalf("delete called = %v, want %v", called, test.wantDeleteCall)
			}
		})
	}
}

func TestHandleNodeDeleteDoesNotExposeDatabaseError(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/admin/nodes/delete", strings.NewReader(`{"node_id":"node-old"}`))
	request.Header.Set("X-Turbo-Admin-Action", "delete-node")
	response := httptest.NewRecorder()

	handleNodeDelete(response, request, func(string) error {
		return errors.New("database connection contains secret")
	})

	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusInternalServerError)
	}
	if strings.Contains(response.Body.String(), "secret") {
		t.Fatalf("response exposed internal error: %s", response.Body.String())
	}
}

func TestAdminNodesTemplateRendersNewColumns(t *testing.T) {
	var output bytes.Buffer
	data := AdminNodesData{
		Nodes: []database.NodeRecord{
			{
				ID:            `node-<unsafe>`,
				Name:          `Home "Mac"`,
				OutboundBytes: 24_440_474,
				LastSeenAt:    time.Date(2026, time.August, 23, 3, 20, 17, 0, time.UTC),
			},
			{
				ID:         `node-active`,
				IsActive:   true,
				LastSeenAt: time.Date(2026, time.August, 23, 3, 21, 17, 0, time.UTC),
			},
		},
	}

	if err := templates.ExecuteTemplate(&output, "admin_nodes.html", data); err != nil {
		t.Fatalf("render template: %v", err)
	}

	html := output.String()
	for _, want := range []string{
		`data-column="name"`,
		`value="Home &#34;Mac&#34;"`,
		`action="/admin/nodes/name" method="post"`,
		`data-max-length="100"`,
		`data-node-row="node-&lt;unsafe&gt;"`,
		`X-Turbo-Admin-Action": "delete-node"`,
		`Lifetime Outbound Traffic`,
		`0.024 GB`,
		`datetime="2026-08-23T03:20:17Z"`,
		`Edit columns`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("rendered template does not contain %q", want)
		}
	}
	if strings.Contains(html, `node-<unsafe>`) {
		t.Fatal("rendered template contains an unescaped node ID")
	}
	if strings.Contains(html, `maxlength=`) {
		t.Fatal("template uses HTML maxlength instead of Unicode-aware validation")
	}
	if !strings.Contains(html, `.name-input { width: 104px;`) {
		t.Fatal("template does not render the compact name input style")
	}
	if !strings.Contains(html, `data-active="true" disabled`) {
		t.Fatal("active node delete action is not disabled")
	}
	for _, unwanted := range []string{`hide-node`, `Show hidden rows`, `turbo-admin-hidden-rows-v1`, `is-row-hidden`} {
		if strings.Contains(html, unwanted) {
			t.Errorf("rendered template still contains removed row-hiding UI %q", unwanted)
		}
	}
}

func TestAdminMutationHandlersRequireAuthentication(t *testing.T) {
	t.Setenv("ADMIN_USERNAME", "admin")
	t.Setenv("ADMIN_PASSWORD", "secret")
	handlers := map[string]http.HandlerFunc{
		"name":   AdminNodeNameHandler,
		"delete": AdminNodeDeleteHandler,
	}

	for name, handler := range handlers {
		t.Run(name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/admin/nodes/"+name, strings.NewReader(`{}`))
			response := httptest.NewRecorder()
			handler(response, request)

			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
			}
			if got := response.Header().Get("WWW-Authenticate"); got == "" {
				t.Fatal("missing WWW-Authenticate header")
			}
		})
	}
}
