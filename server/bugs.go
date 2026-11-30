package server

// Viewer and triage API for the bugs already stored in the findings table.
// It only reads and manages existing records; agents do not create new ones in
// recon-only mode.

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const unassignedTask = "__unassigned__"

var (
	bugSeverities = []string{"critical", "high", "medium", "low"}
	bugStatuses   = []string{"pending", "in_progress", "confirmed", "resolved", "fixed", "false_positive", "ignored", "duplicate", "risk_accepted"}
)

type bugAsset struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Label string `json:"label"`
}

type bug struct {
	ID              string     `json:"id"`
	FindingID       string     `json:"finding_id"`
	VulnClass       string     `json:"vulnclass"`
	Name            string     `json:"name"`
	Severity        string     `json:"severity"`
	Status          string     `json:"status"`
	Summary         string     `json:"summary"`
	Evidence        string     `json:"evidence"`
	Report          string     `json:"report,omitempty"`
	TaskID          string     `json:"task_id,omitempty"`
	TaskDescription string     `json:"task_description,omitempty"`
	Assets          []bugAsset `json:"assets"`
	TS              string     `json:"ts"`

	taskName   string
	taskStatus string
	created    time.Time
}

func (s *Server) registerBugRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/exploration/findings", s.listBugs)
	mux.HandleFunc("GET /api/exploration/findings/stats", s.bugStats)
	mux.HandleFunc("GET /api/exploration/findings/groups", s.bugGroups)
	mux.HandleFunc("GET /api/exploration/findings/asset-tree", s.bugAssetTree)
	mux.HandleFunc("GET /api/exploration/findings/export", s.exportBugs)
	mux.HandleFunc("GET /api/exploration/findings/{id}", s.getBug)
	mux.HandleFunc("GET /api/exploration/findings/{id}/lineage", s.bugLineage)
	mux.HandleFunc("PATCH /api/exploration/findings/{id}", s.patchBug)
	mux.HandleFunc("DELETE /api/exploration/findings/{id}", s.deleteBug)
}

// loadBugs returns every stored bug, newest first. Installations created in
// recon-only mode have no findings table and get an empty list.
func (s *Server) loadBugs() ([]bug, error) {
	var exists bool
	if err := s.m.pg.QueryRow(`SELECT to_regclass('findings') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return []bug{}, err
	}
	labels, err := s.bugAssetLabels()
	if err != nil {
		return nil, err
	}
	rows, err := s.m.pg.Query(`SELECT f.id, f.vulnclass, f.name, f.severity, f.status, f.summary, f.evidence, f.report,
		f.asset_ids::text, f.created_at, t.id, COALESCE(t.name,''), COALESCE(t.description,''), COALESCE(t.status,'')
		FROM findings f LEFT JOIN tasks t ON t.id = f.task_id AND t.deleted_at IS NULL
		ORDER BY f.created_at DESC, f.id DESC LIMIT 5000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []bug{}
	for rows.Next() {
		var b bug
		var id int64
		var taskID sql.NullInt64
		var assetIDs string
		if err := rows.Scan(&id, &b.VulnClass, &b.Name, &b.Severity, &b.Status, &b.Summary, &b.Evidence, &b.Report,
			&assetIDs, &b.created, &taskID, &b.taskName, &b.TaskDescription, &b.taskStatus); err != nil {
			return nil, err
		}
		b.ID = strconv.FormatInt(id, 10)
		b.FindingID = b.ID
		b.TS = b.created.Format(time.RFC3339)
		if taskID.Valid {
			b.TaskID = strconv.FormatInt(taskID.Int64, 10)
		}
		b.Assets = []bugAsset{}
		var ids []int64
		if err := json.Unmarshal([]byte(assetIDs), &ids); err == nil {
			for _, assetID := range ids {
				if asset, ok := labels[assetID]; ok {
					b.Assets = append(b.Assets, asset)
				}
			}
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Server) bugAssetLabels() (map[int64]bugAsset, error) {
	rows, err := s.m.pg.Query(`SELECT id, type, COALESCE(NULLIF(url,''), NULLIF(domain,''),
		CASE WHEN ip <> '' THEN concat_ws(':', ip, port::text) END, NULLIF(app_name,''), NULLIF(root_domain,''), '#' || id)
		FROM assets WHERE id IN (SELECT (jsonb_array_elements_text(asset_ids))::bigint FROM findings)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bugAsset{}
	for rows.Next() {
		var id int64
		var a bugAsset
		if err := rows.Scan(&id, &a.Type, &a.Label); err != nil {
			return nil, err
		}
		a.ID = strconv.FormatInt(id, 10)
		out[id] = a
	}
	return out, rows.Err()
}

func severityRank(severity string) int {
	if i := slices.Index(bugSeverities, severity); i >= 0 {
		return i
	}
	return len(bugSeverities)
}

// filterBugs applies the filters shared by the list, group, tree and export views.
func filterBugs(all []bug, q url.Values) []bug {
	value := func(key string) string {
		if v := q.Get(key); v != "all" {
			return v
		}
		return ""
	}
	severity, status, class := value("severity"), value("status"), value("vulnclass")
	task, scope := value("task_id"), value("asset_scope")
	text := strings.ToLower(strings.TrimSpace(q.Get("q")))
	out := []bug{}
	for _, b := range all {
		if severity != "" && b.Severity != severity || status != "" && b.Status != status || class != "" && b.VulnClass != class {
			continue
		}
		if task == unassignedTask && b.TaskID != "" || task != "" && task != unassignedTask && b.TaskID != task {
			continue
		}
		if scope == "none" && len(b.Assets) > 0 ||
			scope != "" && scope != "none" && !slices.ContainsFunc(b.Assets, func(a bugAsset) bool { return "a:"+a.ID == scope }) {
			continue
		}
		if text != "" && !strings.Contains(strings.ToLower(b.Name+" "+b.VulnClass+" "+b.Summary), text) {
			continue
		}
		out = append(out, b)
	}
	if q.Get("sort") != "time" {
		sort.SliceStable(out, func(i, j int) bool { return severityRank(out[i].Severity) < severityRank(out[j].Severity) })
	}
	return out
}

func pageOf[T any](items []T, q url.Values, fallback int) ([]T, int, int) {
	page := max(atoiDefault(q.Get("page"), 1), 1)
	limit := atoiDefault(q.Get("limit"), fallback)
	if limit <= 0 || limit > 200 {
		limit = fallback
	}
	start := min((page-1)*limit, len(items))
	return items[start:min(start+limit, len(items))], page, limit
}

func withoutReports(items []bug) []bug {
	out := slices.Clone(items)
	for i := range out {
		out[i].Report = ""
	}
	return out
}

func (s *Server) listBugs(w http.ResponseWriter, r *http.Request) {
	all, err := s.loadBugs()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	q := r.URL.Query()
	// ?task=<id> is the task detail tab and expects a bare array.
	if task := q.Get("task"); task != "" {
		out := []bug{}
		if t := s.m.ResolveTask(task); t != nil {
			out = filterBugs(all, url.Values{"task_id": {t.ID}})
		}
		writeJSON(w, 200, withoutReports(out))
		return
	}
	items := filterBugs(all, q)
	if q.Get("page") == "" && q.Get("limit") == "" {
		writeJSON(w, 200, withoutReports(items))
		return
	}
	paged, page, limit := pageOf(items, q, 20)
	writeJSON(w, 200, map[string]any{"items": withoutReports(paged), "total": len(items), "page": page, "page_size": limit})
}

func (s *Server) bugStats(w http.ResponseWriter, r *http.Request) {
	all, err := s.loadBugs()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	counts := map[string]int{}
	classes := []string{}
	tasks := []map[string]any{}
	taskIndex := map[string]int{}
	for _, b := range all {
		counts[b.Severity]++
		if b.Status == "pending" {
			counts["pending"]++
		}
		if b.VulnClass != "" && !slices.Contains(classes, b.VulnClass) {
			classes = append(classes, b.VulnClass)
		}
		if b.TaskID == "" {
			continue
		}
		i, ok := taskIndex[b.TaskID]
		if !ok {
			i = len(tasks)
			taskIndex[b.TaskID] = i
			tasks = append(tasks, map[string]any{"id": b.TaskID, "name": b.taskName, "description": b.TaskDescription, "count": 0})
		}
		tasks[i]["count"] = tasks[i]["count"].(int) + 1
	}
	sort.Strings(classes)
	writeJSON(w, 200, map[string]any{
		"total": len(all), "pending": counts["pending"], "critical": counts["critical"], "high": counts["high"],
		"medium": counts["medium"], "low": counts["low"], "vulnclasses": classes, "tasks": tasks,
	})
}

type bugCounts struct {
	Critical    int    `json:"critical"`
	High        int    `json:"high"`
	Medium      int    `json:"medium"`
	Low         int    `json:"low"`
	LastFoundAt string `json:"last_found_at"`
	last        time.Time
}

func (c *bugCounts) add(b bug) {
	switch b.Severity {
	case "critical":
		c.Critical++
	case "high":
		c.High++
	case "medium":
		c.Medium++
	case "low":
		c.Low++
	}
	if b.created.After(c.last) {
		c.last, c.LastFoundAt = b.created, b.TS
	}
}

func (s *Server) bugGroups(w http.ResponseWriter, r *http.Request) {
	all, err := s.loadBugs()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	type group struct {
		TaskID          *string `json:"task_id"`
		TaskName        string  `json:"task_name"`
		TaskDescription string  `json:"task_description"`
		TaskStatus      string  `json:"task_status"`
		Count           int     `json:"count"`
		bugCounts
	}
	q := r.URL.Query()
	items := filterBugs(all, q)
	groups := []*group{}
	byTask := map[string]*group{}
	for _, b := range items {
		g := byTask[b.TaskID]
		if g == nil {
			g = &group{TaskName: b.taskName, TaskDescription: b.TaskDescription, TaskStatus: b.taskStatus}
			if b.TaskID != "" {
				id := b.TaskID
				g.TaskID = &id
			}
			byTask[b.TaskID] = g
			groups = append(groups, g)
		}
		g.Count++
		g.add(b)
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].last.After(groups[j].last) })
	paged, page, limit := pageOf(groups, q, 10)
	writeJSON(w, 200, map[string]any{
		"items": paged, "total": len(groups), "finding_total": len(items), "page": page, "page_size": limit,
	})
}

// bugAssetTree returns one flat node per affected asset.
func (s *Server) bugAssetTree(w http.ResponseWriter, r *http.Request) {
	all, err := s.loadBugs()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	type node struct {
		Key   string `json:"key"`
		Kind  string `json:"kind"`
		Label string `json:"label"`
		Self  int    `json:"self"`
		Total int    `json:"total"`
		bugCounts
	}
	q := r.URL.Query()
	q.Del("asset_scope")
	items := filterBugs(all, q)
	nodes := []*node{}
	byKey := map[string]*node{}
	add := func(key, kind, label string, b bug) {
		n := byKey[key]
		if n == nil {
			n = &node{Key: key, Kind: kind, Label: label}
			byKey[key] = n
			nodes = append(nodes, n)
		}
		n.Self++
		n.Total++
		n.add(b)
	}
	for _, b := range items {
		if len(b.Assets) == 0 {
			add("none", "none", "Unlinked", b)
		}
		for _, a := range b.Assets {
			add("a:"+a.ID, a.Type, a.Label, b)
		}
	}
	sort.SliceStable(nodes, func(i, j int) bool { return nodes[i].Total > nodes[j].Total })
	writeJSON(w, 200, map[string]any{"nodes": nodes, "finding_total": len(items), "truncated": false})
}

func (s *Server) findBug(w http.ResponseWriter, id string) (bug, bool) {
	all, err := s.loadBugs()
	if err != nil {
		writeErr(w, 500, err.Error())
		return bug{}, false
	}
	if i := slices.IndexFunc(all, func(b bug) bool { return b.ID == id }); i >= 0 {
		return all[i], true
	}
	writeErr(w, 404, "bug not found")
	return bug{}, false
}

func (s *Server) getBug(w http.ResponseWriter, r *http.Request) {
	if b, ok := s.findBug(w, r.PathValue("id")); ok {
		writeJSON(w, 200, b)
	}
}

// bugLineage reports no attack path; recon-only mode does not rebuild it.
func (s *Server) bugLineage(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"nodes": []any{}, "edges": []any{}})
}

func (s *Server) patchBug(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Status    *string `json:"status"`
		Severity  *string `json:"severity"`
		Name      *string `json:"name"`
		VulnClass *string `json:"vulnclass"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, 400, "bad json: "+err.Error())
		return
	}
	if body.Status != nil && !slices.Contains(bugStatuses, *body.Status) {
		writeErr(w, 400, "bad status")
		return
	}
	if body.Severity != nil && !slices.Contains(bugSeverities, *body.Severity) {
		writeErr(w, 400, "bad severity")
		return
	}
	if _, ok := s.findBug(w, id); !ok {
		return
	}
	if _, err := s.m.pg.Exec(`UPDATE findings SET status = COALESCE($2, status), severity = COALESCE($3, severity),
		name = COALESCE($4, name), vulnclass = COALESCE($5, vulnclass) WHERE id = $1`,
		id, body.Status, body.Severity, body.Name, body.VulnClass); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if b, ok := s.findBug(w, id); ok {
		writeJSON(w, 200, b)
	}
}

func (s *Server) deleteBug(w http.ResponseWriter, r *http.Request) {
	b, ok := s.findBug(w, r.PathValue("id"))
	if !ok {
		return
	}
	if _, err := s.m.pg.Exec(`DELETE FROM findings WHERE id = $1`, b.ID); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	id, _ := strconv.ParseInt(b.ID, 10, 64)
	writeJSON(w, 200, map[string]any{"deleted": true, "id": id})
}

func bugMarkdown(b bug) string {
	var out strings.Builder
	title := b.Name
	if title == "" {
		title = b.VulnClass
	}
	fmt.Fprintf(&out, "# Bug #%s: %s\n\n- Severity: %s\n- Status: %s\n- Task: %s\n- Found: %s\n",
		b.ID, title, b.Severity, b.Status, b.TaskDescription, b.TS)
	for _, a := range b.Assets {
		fmt.Fprintf(&out, "- Asset: %s\n", a.Label)
	}
	fmt.Fprintf(&out, "\n## Summary\n\n%s\n\n## Evidence\n\n%s\n", b.Summary, b.Evidence)
	if b.Report != "" {
		fmt.Fprintf(&out, "\n## Report\n\n%s\n", b.Report)
	}
	return out.String()
}

// csvCell stops spreadsheet programs from evaluating scanned text as a formula.
func csvCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

func (s *Server) exportBugs(w http.ResponseWriter, r *http.Request) {
	all, err := s.loadBugs()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	q := r.URL.Query()
	items := all
	switch q.Get("scope") {
	case "selected":
		ids := strings.Split(q.Get("ids"), ",")
		items = slices.DeleteFunc(slices.Clone(all), func(b bug) bool { return !slices.Contains(ids, b.ID) })
	case "filtered", "":
		items = filterBugs(all, q)
	}

	var body bytes.Buffer
	var contentType, ext string
	switch q.Get("format") {
	case "md-single":
		contentType, ext = "text/markdown; charset=utf-8", "md"
		for _, b := range items {
			body.WriteString(bugMarkdown(b) + "\n---\n\n")
		}
	case "md-zip":
		contentType, ext = "application/zip", "zip"
		archive := zip.NewWriter(&body)
		for _, b := range items {
			file, err := archive.Create("bug-" + b.ID + ".md")
			if err == nil {
				_, err = file.Write([]byte(bugMarkdown(b)))
			}
			if err != nil {
				writeErr(w, 500, err.Error())
				return
			}
		}
		if err := archive.Close(); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	case "csv":
		contentType, ext = "text/csv; charset=utf-8", "csv"
		body.WriteString("Feff")
		table := csv.NewWriter(&body)
		_ = table.Write([]string{"id", "severity", "status", "name", "class", "task", "assets", "summary", "found"})
		for _, b := range items {
			labels := make([]string, len(b.Assets))
			for i, a := range b.Assets {
				labels[i] = a.Label
			}
			row := []string{b.ID, b.Severity, b.Status, b.Name, b.VulnClass, b.TaskDescription, strings.Join(labels, " | "), b.Summary, b.TS}
			for i := range row {
				row[i] = csvCell(row[i])
			}
			_ = table.Write(row)
		}
		table.Flush()
	case "json":
		contentType, ext = "application/json; charset=utf-8", "json"
		_ = json.NewEncoder(&body).Encode(items)
	default:
		writeErr(w, 400, "bad format")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="bugs-%s.%s"`, time.Now().Format("20060102-150405"), ext))
	_, _ = w.Write(body.Bytes())
}
