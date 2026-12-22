package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func (m mcpTestClient) rest(t *testing.T, method, path string, body any, status int) string {
	t.Helper()
	var data bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&data).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, path, &data)
	r.Header.Set("X-Community", "1")
	r.Header.Set("Authorization", "Bearer "+m.Token)
	w := httptest.NewRecorder()
	m.h.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s got %d expected %d: %s", method, path, w.Code, status, w.Body)
	}
	return w.Body.String()
}

func TestAdminPublish(t *testing.T) {
	s, anon := mirrorServer(t, stubMirror(t, confirmMirror))
	owner, other, admin := anon.login(t, "maya"), anon.login(t, "noah"), anon.login(t, "alex")
	resource, private := strings.Repeat("a", 64), strings.Repeat("b", 64)
	jobSQL(t, s, "INSERT INTO assets(id,owner_id,mime) VALUES($1,2,'image/png'),($2,2,'image/png')", resource, private)
	body := "![Chart](/media/" + resource + ")"
	a := saveDoc(t, owner, "", object{"title": "Initial", "body": body, "status": "published"})
	path := "/api/articles/" + a.Slug
	edit := object{"title": "Correction", "body": body, "status": "published", "version": 1}
	publish := issueMCPToken(t, admin, "publish")
	publish.rest(t, "GET", path+"?edit=1", nil, 404)
	for _, scope := range []string{"read", "draft"} {
		issueMCPToken(t, admin, scope).rest(t, "PUT", path, edit, 403)
	}
	issueMCPToken(t, other, "publish").rest(t, "PUT", path, edit, 409)
	for _, status := range []string{"draft", "revision"} {
		edit["status"] = status
		publish.rest(t, "PUT", path, edit, 409)
	}
	edit["status"] = "published"
	edit["body"] = "![Unlinked](/media/" + private + ")"
	publish.rest(t, "PUT", path, edit, 422)
	edit["body"] = body
	checkJobs(t, s, `SELECT version=1 AND title='Initial' AND NOT EXISTS (SELECT FROM moderation_actions)
 AND (SELECT count(*) FROM article_revisions WHERE article_id=$1)=1 FROM articles WHERE id=$1`, a.ID)
	updated := publish.rest(t, "PUT", path, edit, 200)
	mustContain(t, updated, `"version":2`, true)
	publish.rest(t, "PUT", path, edit, 409)
	checkJobs(t, s, `SELECT a.version=2 AND a.author_id=2 AND r.editor_id=1 AND a.title='Correction'
 AND EXISTS(SELECT FROM article_assets WHERE article_id=a.id AND asset_id=$2)
 AND (SELECT count(*) FROM moderation_actions WHERE actor=1 AND action='edit_article' AND target=a.id)=1
 AND EXISTS(SELECT FROM editorial_jobs WHERE article_id=a.id AND version=2 AND mirror_actor=1 AND mirror_action='Update')
 FROM articles a JOIN article_revisions r ON a.id=r.article_id AND a.version=r.version WHERE a.id=$1`, a.ID, resource)
	mustContain(t, admin.call(t, "GET", "/api/audit", nil, 200), "edit_article", true)
	edit["version"] = 2
	admin.call(t, "PUT", path, edit, 200)
	saveDoc(t, owner, a.Slug, object{"status": "revision", "title": "Private changes", "body": "Private", "version": 3})
	for _, v := range []int{3, 4} {
		edit["version"] = v
		publish.rest(t, "PUT", path, edit, 409)
	}
	mustContain(t, owner.call(t, "GET", path+"?edit=1", nil, 200), "Private changes", true)
	admin.call(t, "POST", fmt.Sprintf("/api/articles/%d/archive", a.ID), nil, 200)
	publish.rest(t, "PUT", path, edit, 409)
}

func TestAdminPublishReconcile(t *testing.T) {
	s, anon := mirrorServer(t, stubMirror(t, confirmMirror))
	owner, admin := anon.login(t, "maya"), anon.login(t, "alex")
	a := saveDoc(t, owner, "", object{"title": "Original", "body": "Published", "status": "published"})
	path := "/api/articles/" + a.Slug
	edit := object{"title": "Corrected", "body": "Published", "status": "published", "version": 1}
	jobSQL(t, s, "ALTER TABLE moderation_actions ADD CONSTRAINT unavailable CHECK (false)")
	admin.call(t, "PUT", path, edit, 500)
	checkJobs(t, s, `SELECT title='Original' AND version=1 AND
 (SELECT count(*) FROM editorial_jobs WHERE article_id=a.id)=1 FROM articles a WHERE id=$1`, a.ID)
	jobSQL(t, s, "ALTER TABLE moderation_actions DROP CONSTRAINT unavailable")
	admin.call(t, "PUT", path, edit, 200)
	jobSQL(t, s, "UPDATE editorial_jobs SET state='ready' WHERE article_id=$1", a.ID)
	var preview struct{ Items []reconcileItem }
	if err := json.Unmarshal([]byte(admin.call(t, "GET", "/api/admin/mirrors/portal/reconcile", nil, 200)), &preview); err != nil {
		t.Fatal(err)
	}
	for _, item := range preview.Items {
		if item.ID == a.ID && item.Actor == 1 && item.Version == 2 {
			return
		}
	}
	t.Fatal("mirror reconciliation must preserve the editor")
}
