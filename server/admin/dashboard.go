package admin

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"server/database"
	"strings"
	"unicode/utf8"
)

const maxNodeNameLength = 100

//go:embed templates/admin_nodes.html
var adminNodesTemplate string

var templates = template.Must(template.New("admin_nodes.html").Funcs(template.FuncMap{
	"formatGB":          formatGigabytes,
	"maxNodeNameLength": func() int { return maxNodeNameLength },
}).Parse(adminNodesTemplate))

type AdminNodesData struct {
	Nodes     []database.NodeRecord
	ProxyHost string
	ProxyPort string
	NodeURL   string
}

func AdminNodesHandler(w http.ResponseWriter, r *http.Request) {
	if !checkBasicAuth(w, r) {
		return
	}

	nodes, err := database.ListNodesWithProxyUsers(100)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to load nodes: %v", err), http.StatusInternalServerError)
		return
	}

	proxyHost := proxyHost(r)
	proxyPort := firstEnv("PROXY_PUBLIC_PORT", "SOCKS_PUBLIC_PORT", "SOCKS_PORT")
	for i := range nodes {
		if nodes[i].ProxyUser != nil {
			nodes[i].ProxyLink = proxyLink(proxyHost, proxyPort, *nodes[i].ProxyUser)
		}
	}

	err = templates.ExecuteTemplate(w, "admin_nodes.html", AdminNodesData{
		Nodes:     nodes,
		ProxyHost: proxyHost,
		ProxyPort: proxyPort,
		NodeURL:   os.Getenv("TURBO_NODE_URL"),
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Internal Server Error: %v", err), http.StatusInternalServerError)
	}
}

func AdminNodeNameHandler(w http.ResponseWriter, r *http.Request) {
	if !checkBasicAuth(w, r) {
		return
	}
	handleNodeNameUpdate(w, r, database.UpdateNodeName)
}

func AdminNodeDeleteHandler(w http.ResponseWriter, r *http.Request) {
	if !checkBasicAuth(w, r) {
		return
	}
	handleNodeDelete(w, r, database.DeleteInactiveNode)
}

type nodeNameUpdateRequest struct {
	NodeID string `json:"node_id"`
	Name   string `json:"name"`
}

type nodeNameUpdater func(id string, name string) error
type nodeDeleter func(id string) error

func handleNodeNameUpdate(w http.ResponseWriter, r *http.Request, update nodeNameUpdater) {
	if !validateAdminJSONAction(w, r, "update-node-name") {
		return
	}

	var request nodeNameUpdateRequest
	if !decodeSingleJSONRequest(w, r, &request) {
		return
	}

	request.NodeID = strings.TrimSpace(request.NodeID)
	if request.NodeID == "" {
		writeJSONError(w, "node_id is required", http.StatusBadRequest)
		return
	}
	if strings.ContainsRune(request.Name, '\x00') {
		writeJSONError(w, "name contains an unsupported character", http.StatusBadRequest)
		return
	}
	if utf8.RuneCountInString(request.Name) > maxNodeNameLength {
		writeJSONError(w, fmt.Sprintf("name must be at most %d characters", maxNodeNameLength), http.StatusBadRequest)
		return
	}

	if err := update(request.NodeID, request.Name); err != nil {
		if errors.Is(err, database.ErrNodeNotFound) {
			writeJSONError(w, "node not found", http.StatusNotFound)
			return
		}
		log.Printf("Failed to update name for node %q: %v", request.NodeID, err)
		writeJSONError(w, "failed to update node name", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "name": request.Name})
}

type nodeDeleteRequest struct {
	NodeID string `json:"node_id"`
}

func handleNodeDelete(w http.ResponseWriter, r *http.Request, deleteNode nodeDeleter) {
	if !validateAdminJSONAction(w, r, "delete-node") {
		return
	}

	var request nodeDeleteRequest
	if !decodeSingleJSONRequest(w, r, &request) {
		return
	}

	request.NodeID = strings.TrimSpace(request.NodeID)
	if request.NodeID == "" {
		writeJSONError(w, "node_id is required", http.StatusBadRequest)
		return
	}

	if err := deleteNode(request.NodeID); err != nil {
		if errors.Is(err, database.ErrNodeNotDeletable) {
			writeJSONError(w, "only inactive nodes can be deleted", http.StatusConflict)
			return
		}
		log.Printf("Failed to delete inactive node %q: %v", request.NodeID, err)
		writeJSONError(w, "failed to delete node", http.StatusInternalServerError)
		return
	}

	log.Printf("Deleted inactive node record %q", request.NodeID)
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func validateAdminJSONAction(w http.ResponseWriter, r *http.Request, action string) bool {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSONError(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	if r.Header.Get("X-Turbo-Admin-Action") != action {
		writeJSONError(w, "missing admin action header", http.StatusForbidden)
		return false
	}
	return true
}

func decodeSingleJSONRequest(w http.ResponseWriter, r *http.Request, destination any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		writeJSONError(w, "invalid request body", http.StatusBadRequest)
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeJSONError(w, "request body must contain one JSON object", http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSONError(w http.ResponseWriter, message string, status int) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func formatGigabytes(bytes uint64) string {
	return fmt.Sprintf("%.3f GB", float64(bytes)/1_000_000_000)
}

func firstEnv(keys ...string) string {
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return ""
}

func proxyHost(r *http.Request) string {
	if host := firstEnv("PROXY_PUBLIC_HOST", "SOCKS_PUBLIC_HOST"); host != "" {
		return host
	}

	host, _, err := net.SplitHostPort(r.Host)
	if err == nil {
		return host
	}
	return r.Host
}

func proxyLink(host string, port string, user database.ProxyUser) string {
	if host == "" || port == "" {
		return ""
	}
	return fmt.Sprintf("socks5://%s:%s@%s:%s", user.Username, user.Password, host, port)
}

func checkBasicAuth(w http.ResponseWriter, r *http.Request) bool {
	username, password, ok := r.BasicAuth()
	if ok && username == os.Getenv("ADMIN_USERNAME") && password == os.Getenv("ADMIN_PASSWORD") {
		return true
	}

	w.Header().Set("WWW-Authenticate", `Basic realm="Turbo Admin"`)
	http.Error(w, "admin authentication required", http.StatusUnauthorized)
	return false
}
