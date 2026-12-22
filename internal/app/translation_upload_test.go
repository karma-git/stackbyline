package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/store"
	"github.com/pressly/goose/v3"
)

func translationServer(t *testing.T, c Config) (*server, client) {
	t.Helper()
	c.Demo, c.MCP, c.Reader = true, true, true
	c.Origin, c.Media = "http://localhost:3000", t.TempDir()
	s := &server{Config: c, pool: testPool(t)}
	h, err := New(t.Context(), c, s.pool)
	if err != nil {
		t.Fatal(err)
	}
	return s, client{h: h}
}

func TestManualTranslation(t *testing.T) {
	s, anon := translationServer(t, Config{ManualTranslation: true})
	owner, other, admin, member := anon.login(t, "maya"), anon.login(t, "noah"), anon.login(t, "alex"), anon.login(t, "sam")
	author := issueMCPToken(t, owner, "draft")
	read := issueMCPToken(t, member, "read")
	manager := issueMCPToken(t, admin, "publish")
	a := saveDoc(t, owner, "", object{"title": "Connection pool", "status": "published", "body": "Read [the guide](https://example.org/pools) and use `db`.", "tags": []string{"sql"}})
	path := "/api/articles/" + a.Slug
	review := path + "/translation"
	approve := review + "/approve"
	input := object{"version": 1, "language": "ru", "title": "Пул соединений", "description": "Настройка", "body_md": "Читайте [руководство](https://example.org/pools) и используйте `db`."}
	me := owner.call(t, "GET", "/api/me", nil, 200)
	mustContain(t, me, `"translation":true`, true)
	mustContain(t, me, `"translation_generation":false`, true)
	if w := owner.send("POST", review, object{"version": 1}); w.Code != http.StatusMethodNotAllowed && w.Code != http.StatusNotFound {
		t.Fatal(w.Code)
	}
	for _, key := range []string{"immediate", "publish", "body_html", "tags"} {
		input[key] = true
		owner.call(t, "PUT", review, input, 400)
		delete(input, key)
	}
	for _, test := range []struct {
		key    string
		value  any
		status int
	}{
		{"version", 2, 409}, {"language", "en", 422}, {"language", "", 422}, {"language", "fr", 422},
		{"title", "", 422}, {"description", strings.Repeat("x", 401), 422}, {"body_md", "plain", 422},
		{"body_md", "Читайте [руководство](https://example.org/changed) и используйте `db`.", 422},
		{"body_md", "Читайте [руководство](https://example.org/pools) и используйте `other`.", 422},
	} {
		prev := input[test.key]
		input[test.key] = test.value
		author.rest(t, "PUT", review, input, test.status)
		input[test.key] = prev
	}
	member.call(t, "PUT", review, input, 403)
	other.call(t, "PUT", review, input, 403)
	read.rest(t, "PUT", review, input, 403)
	issueMCPToken(t, admin, "draft").rest(t, "PUT", review, input, 403)
	manager.rest(t, "GET", review, nil, 404)
	var source articleDocument
	read.call(t, "get_translation_source", object{"slug": a.Slug}, 0, &source)
	if source.Version != 1 || source.Language != "en" || !strings.Contains(source.Body, "the guide") {
		t.Fatal(source)
	}
	var first translationReceipt
	raw := manager.rest(t, "PUT", review, input, 200)
	if json.Unmarshal([]byte(raw), &first) != nil || first.DraftID <= 0 || first.ReviewURL != s.Origin+"/translations/"+a.Slug || first.Status != "ready" {
		t.Fatal(raw)
	}
	if retry := author.rest(t, "PUT", review, input, 200); retry != raw {
		t.Fatal("not idempotent", retry)
	}
	checkJobs(t, s, `SELECT count(*)=1 AND min(editor_id)=1 AND NOT EXISTS(SELECT FROM editorial_jobs) FROM translations`)
	mustContain(t, author.rest(t, "GET", review, nil, 200), `"manual":true`, true)
	mustContain(t, owner.call(t, "GET", "/api/translations", nil, 200), a.Slug, true)
	read.rest(t, "GET", review, nil, 403)
	admin.call(t, "POST", approve, object{"version": 1}, 404)
	author.rest(t, "POST", approve, object{"version": 1}, 403)
	manager.rest(t, "POST", approve, object{"version": 1}, 403)
	for _, p := range []string{path, "/api/articles?lang=ru", "/api/reader/" + a.Slug + "?lang=ru"} {
		mustContain(t, member.call(t, "GET", p, nil, 200), "Пул соединений", false)
	}
	args := object{"slug": a.Slug, "language": "ru"}
	read.call(t, "get_article", args, 404, nil)
	member.call(t, "GET", path+"/export?lang=ru", nil, 404)
	owner.call(t, "POST", approve, object{"version": 1, "draft_id": first.DraftID}, 200)
	mustContain(t, owner.call(t, "GET", "/api/translations", nil, 200), a.Slug, false)
	mustContain(t, author.rest(t, "PUT", review, input, 200), `"status":"published"`, true)
	for _, p := range []string{path, path + "/export?lang=ru", "/api/articles?lang=ru", "/api/articles?q=" + url.QueryEscape("соединений"), "/api/reader?lang=ru", "/api/reader/" + a.Slug + "?lang=ru"} {
		mustContain(t, member.call(t, "GET", p, nil, 200), "Пул соединений", true)
	}
	read.call(t, "get_article", args, 0, &source)
	if source.Language != "ru" || source.Title != "Пул соединений" || source.SourceLanguage != "en" || len(source.Tags) != 1 {
		t.Fatal(source)
	}
	var results searchResults
	read.call(t, "search_articles", object{"q": "соединений"}, 0, &results)
	if len(results.Articles) != 1 || results.Articles[0].Language != "ru" || results.Articles[0].SourceLanguage != "en" {
		t.Fatal(results)
	}
	for _, p := range []string{"/article/" + a.Slug + "?lang=ru", "/?lang=ru", "/feed.xml?lang=ru"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", p, nil)
		fn := s.publicView(nil)
		if strings.HasPrefix(p, "/feed.xml") {
			fn = s.rss
		}
		if strings.HasPrefix(p, "/article/") {
			r.SetPathValue("slug", a.Slug)
		}
		s.handle(fn, false).ServeHTTP(w, r)
		mustContain(t, w.Body.String(), "Пул соединений", true)
		mustContain(t, w.Body.String(), "?lang=ru", true)
	}
	input["title"] = "Новый вариант"
	input["slug"] = a.Slug
	read.call(t, "save_translation_draft", input, 403, nil)
	var second translationReceipt
	author.call(t, "save_translation_draft", input, 0, &second)
	if second.DraftID <= first.DraftID {
		t.Fatal(second)
	}
	owner.call(t, "POST", approve, object{"version": 1}, 409)
	owner.call(t, "POST", approve, object{"version": 1, "draft_id": first.DraftID}, 409)
	mustContain(t, member.call(t, "GET", path, nil, 200), "Новый вариант", false)
	mustContain(t, member.call(t, "GET", path, nil, 200), "Пул соединений", true)
	owner.call(t, "POST", approve, object{"version": 1, "draft_id": second.DraftID}, 200)
	mustContain(t, member.call(t, "GET", path, nil, 200), "Новый вариант", true)
	checkJobs(t, s, `SELECT count(*)=2 AND NOT EXISTS(SELECT FROM editorial_jobs) FROM translations`)

	saveDoc(t, owner, a.Slug, object{"title": "Private changes", "body": "Draft", "status": "revision", "version": 1})
	manager.call(t, "save_translation_draft", input, 409, nil)
	manager.call(t, "get_translation_source", object{"slug": a.Slug}, 0, &source)
	if source.Version != 1 || source.Title != "Connection pool" {
		t.Fatal(source)
	}
	author.call(t, "get_translation_source", object{"slug": a.Slug}, 0, &source)
	if source.Version != 2 || source.Title != "Private changes" {
		t.Fatal(source)
	}
	author.call(t, "save_translation_draft", input, 409, nil)
	input["version"], input["body_md"] = 2, "Черновик"
	author.call(t, "save_translation_draft", input, 0, &second)
	owner.call(t, "POST", approve, object{"version": 2, "draft_id": second.DraftID}, 200)
	mustContain(t, member.call(t, "GET", path, nil, 200), "Private changes", true)
	private := saveDoc(t, owner, "", object{"title": "Secret", "body": "Secret", "status": "draft"})
	input["slug"] = private.Slug
	manager.call(t, "get_translation_source", object{"slug": private.Slug}, 404, nil)
	manager.call(t, "save_translation_draft", input, 404, nil)
}

func TestEnglishTranslationAndAudio(t *testing.T) {
	synth := &fakeSpeech{}
	translator := translateFunc(func(ctx context.Context, d document.Document) (document.Document, error) {
		if d.Language != "en" || d.Body != "Pool" {
			t.Fatal(d)
		}
		d.Title, d.Body, d.Language = "Соединения", "Пул", "ru"
		return d, nil
	})
	s, anon := translationServer(t, Config{Translator: translator, Speech: synth, Voices: map[string]string{"en": "English", "ru": "Russian"}})
	owner, member := anon.login(t, "maya"), anon.login(t, "sam")
	a := saveDoc(t, owner, "", object{"title": "Connection с кириллицей", "language": "en", "body": "Pool", "status": "published"})
	path := "/api/articles/" + a.Slug
	review := path + "/translation"
	reader := "/api/reader/" + a.Slug
	mustContain(t, member.call(t, "GET", path+"/export", nil, 200), "language: en", true)
	checkJobs(t, s, `SELECT lang='ru' FROM editorial_jobs WHERE article_id=$1`, a.ID)
	runTwice(t, s, nextJob(t, s))
	raw := owner.call(t, "GET", review, nil, 200)
	mustContain(t, raw, `"language":"ru"`, true)
	mustContain(t, raw, `"english"`, false)
	owner.call(t, "POST", review+"/approve", object{"version": 1}, 200)
	for _, lang := range []string{"en", "ru"} {
		owner.call(t, "POST", path+"/speech", object{"lang": lang, "version": 1}, 200)
		runTwice(t, s, nextJob(t, s))
		if synth.lang != lang || strings.Contains(synth.text, "Пул") != (lang == "ru") {
			t.Fatal(synth)
		}
	}
	get := func(lang string) readerArticle {
		t.Helper()
		var item readerArticle
		if err := json.Unmarshal([]byte(member.call(t, "GET", reader+"?lang="+lang, nil, 200)), &item); err != nil {
			t.Fatal(err)
		}
		if item.Language != lang || item.TranslationLanguage != "ru" || item.SourceLanguage != "en" {
			t.Fatal(item)
		}
		return item
	}
	en, ru := get("en"), get("ru")
	if en.Audio == nil || ru.Audio == nil || en.Audio.Language != "en" || ru.Audio.Language != "ru" || en.Revision == ru.Revision || ru.Title != "Соединения" {
		t.Fatal(en, ru)
	}
	next := object{"version": 1, "title": "Новое название", "body_md": "Другой пул", "language": "ru"}
	var receipt translationReceipt
	raw = owner.call(t, "PUT", review, next, 200)
	if json.Unmarshal([]byte(raw), &receipt) != nil {
		t.Fatal(raw)
	}
	member.call(t, "GET", ru.Audio.URL, nil, 200)
	if get("ru").Revision != ru.Revision {
		t.Fatal("draft changed published revision")
	}
	owner.call(t, "POST", review+"/approve", object{"version": 1, "draft_id": receipt.DraftID}, 200)
	if got := get("ru"); got.Audio != nil || got.Revision == ru.Revision || got.Title != "Новое название" {
		t.Fatal(got)
	}
	member.call(t, "GET", ru.Audio.URL, nil, 404)
	member.call(t, "GET", en.Audio.URL, nil, 200)
	owner.call(t, "POST", path+"/speech", object{"lang": "ru", "version": 1}, 200)
	runTwice(t, s, nextJob(t, s))
	if latest := get("ru"); latest.Audio == nil || latest.Audio.URL == ru.Audio.URL {
		t.Fatal(latest)
	}
	cfg := s.Config
	cfg.Translator = nil
	h, err := New(t.Context(), cfg, s.pool)
	if err != nil {
		t.Fatal(err)
	}
	disabled := client{h, member.cookie}
	disabled.call(t, "GET", en.Audio.URL, nil, 200)
	mustContain(t, disabled.call(t, "GET", reader+"?lang=ru", nil, 200), "Новое название", false)
	disabled.call(t, "GET", path+"/export?lang=ru", nil, 404)
	saveDoc(t, owner, a.Slug, object{"title": "Revision 2", "body": "More", "version": 1, "status": "published"})
	if got := get("ru"); !got.Stale || got.Audio != nil {
		t.Fatal(got)
	}
	owner.call(t, "POST", path+"/speech", object{"lang": "ru", "version": 2}, 422)
	saveDoc(t, owner, a.Slug, object{"title": "Русский оригинал", "body": "Пул", "version": 2, "status": "published"})
	mustContain(t, member.call(t, "GET", path, nil, 200), "Новое название", false)
	checkJobs(t, s, `SELECT lang='en' FROM editorial_jobs WHERE version=3 AND article_id=$1`, a.ID)
}

func TestUploadFencesGeneration(t *testing.T) {
	ctx := t.Context()
	s, anon := translationServer(t, Config{Translator: &fakeTranslator{}})
	owner := anon.login(t, "maya")
	a := saveDoc(t, owner, "", object{"title": "Статья", "body": "Текст", "status": "published"})
	id := nextJob(t, s)
	lease, err := s.claimJob(ctx, id)
	if err != nil || lease.id != id {
		t.Fatal(lease, err)
	}
	result, err := s.translate(ctx, lease.job)
	if err != nil {
		t.Fatal(err)
	}
	review := "/api/articles/" + a.Slug + "/translation"
	in := object{"version": 1, "language": "en", "title": "Uploaded", "body_md": "Text"}
	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { responses <- owner.send("PUT", review, in) }()
	}
	for range 2 {
		if w := <-responses; w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
	}
	if err = s.finishJob(ctx, lease, result); !errors.Is(err, errLeaseLost) {
		t.Fatal(err)
	}
	owner.call(t, "POST", review, object{"version": 1}, 200)
	runTwice(t, s, id)
	checkJobs(t, s, `SELECT count(*)=1 AND min(title)='Uploaded' FROM translations`)
	checkJobs(t, s, `SELECT state='cancelled' AND attempts=0 AND lease_until IS NULL FROM editorial_jobs WHERE id=$1`, id)
	if sent, err := s.dispatch(ctx, &fakeBroker{}); sent || err != nil {
		t.Fatal("cancelled job redelivered", err)
	}
	saveDoc(t, owner, "", object{"title": "123", "body": "`echo рус`\n\nhttps://example.org", "status": "published"})
	checkJobs(t, s, `SELECT language='und' AND NOT EXISTS(SELECT FROM editorial_jobs WHERE article_id=a.id) FROM articles a WHERE title='123'`)
}

func TestTranslationMigration(t *testing.T) {
	ctx := t.Context()
	s := jobServer(t)
	sql := stdlib.OpenDBFromPool(s.pool)
	defer sql.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, sql, os.DirFS("../store/migrations"))
	if err != nil {
		t.Fatal(err)
	}
	down := func() {
		t.Helper()
		if _, err := provider.ApplyVersion(ctx, 18, false); err != nil {
			t.Fatal(err)
		}
	}
	down()
	jobSQL(t, s, `INSERT INTO articles(slug,author_id,title,description,tags,body_md,body_html,status,published_at,version)
 VALUES('old',1,'Оригинал','','{}','Текст','Текст','published',now(),2),
 ('current',1,'Заголовок','','{}','Слова','Слова','published',now(),1),
 ('english',1,'Original','','{}','Text','Text','published',now(),1);
 INSERT INTO article_revisions(article_id,version,editor_id,document) VALUES
 (1,1,1,'{"title":"Первая","body":"Текст"}'),(1,2,1,'{"title":"Оригинал","body":"Текст"}'),
 (1,3,1,'{"title":"Приватная","body":"Черновик"}'),(2,1,1,'{"title":"Заголовок","body":"Слова"}');
 INSERT INTO translations(article_id,version,title,description,body_md,body_html) VALUES
 (1,1,'Approved','','Text','Text'),(1,2,'Waiting','','Text','Text'),(1,3,'Private','','Draft','Draft'),
 (2,1,'Current','','Words','Words');
 UPDATE articles SET english_version=1 WHERE id IN (1,2);
 UPDATE articles SET pending_version=3 WHERE id=1;
 INSERT INTO editorial_jobs(article_id,version,kind,lang,state) VALUES
 (2,1,'speech','en','ready'),(2,1,'speech','ru','ready'),(1,3,'translation','en','ready');
 INSERT INTO job_outbox(job_id,send_epoch) SELECT id,5 FROM editorial_jobs;
 INSERT INTO speech_tracks VALUES (1,repeat('a',64)),(2,repeat('b',64))`)
	for range 2 {
		if err = store.Migrate(ctx, s.pool); err != nil {
			t.Fatal(err)
		}
		checkJobs(t, s, `SELECT count(*)=2 AND bool_and(e.title IN ('Current','Approved')) FROM translation_publications tp JOIN translations e ON e.id=tp.translation_id`)
		checkJobs(t, s, `SELECT count(*)=4 AND bool_and(language='en') FROM translations`)
		checkJobs(t, s, `SELECT count(*)=3 AND bool_and((language='en')=(id=3)) AND bool_and(language IS NOT NULL) FROM articles`)
		checkJobs(t, s, `SELECT count(*)=3 AND sum(send_epoch)=15 AND bool_and((kind='speech' AND lang='en')=(translation_id IS NOT NULL)) FROM editorial_jobs j JOIN job_outbox o ON j.id=o.job_id`)
		checkJobs(t, s, `SELECT count(*)=2 FROM speech_tracks`)
		d, err := s.readArticle(ctx, 1, "old", "en")
		if err != nil || d.Version != 1 || !d.Stale || d.Title != "Approved" {
			t.Fatal(d, err)
		}
		down()
		checkJobs(t, s, `SELECT english_version=1 AND pending_version=3 FROM articles WHERE id=1`)
	}
	if err = store.Migrate(ctx, s.pool); err != nil {
		t.Fatal(err)
	}
}
