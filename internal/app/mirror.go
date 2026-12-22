package app

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/gitpublish"
)

type mirrorWriter interface {
	Deliver(context.Context, gitpublish.Change, func(string) error) (gitpublish.Receipt, error)
}
type mirrorConnection struct {
	gitpublish.Config
	mirrorWriter
}

func mirrorTarget(c gitpublish.Config) string {
	data, _ := json.Marshal([]string{c.ID, c.Installation(), strconv.FormatInt(c.Project, 10), c.Branch, c.Directory})
	return digest(string(data))
}

func (c Config) mirrorIssuers() map[string]string {
	result := map[string]string{}
	if c.git != nil {
		for target, m := range c.git.mirrors {
			result[target] = m.IdentityIssuer
		}
	}
	return result
}

// The caller holds the article row until commit. A withdrawal has its own
// event even when it references exactly the same revision as a publication.
func enqueueMirror(ctx context.Context, tx pgx.Tx, target string, article int64, version int, actor int64, action string) error {
	_, err := tx.Exec(ctx, `WITH binding AS (
 INSERT INTO git_mirror_bindings(target,article_id,published_version) VALUES($1,$2,$3)
 ON CONFLICT(target,article_id) DO UPDATE SET event=git_mirror_bindings.event+1,published_version=excluded.published_version
 RETURNING event), pending AS (
 INSERT INTO editorial_jobs(article_id,version,kind,lang,mirror_target,mirror_event,mirror_actor,mirror_action)
 SELECT $2,$3,'mirror','',$1,event,$4,CASE WHEN $5='Publish' AND event>1 THEN 'Update' ELSE $5 END
 FROM binding RETURNING id)
 INSERT INTO job_outbox(job_id) SELECT id FROM pending`, target, article, version, actor, action)
	return err
}

func (s *server) publishMirrors(ctx context.Context, tx pgx.Tx, article int64, version int, actor int64) error {
	if !s.mirrorsEnabled() {
		return nil
	}
	for target := range s.git.mirrors {
		if err := enqueueMirror(ctx, tx, target, article, version, actor, "Publish"); err != nil {
			return err
		}
	}
	return nil
}

// Invalidate even paused writes. An already transmitted push leaves its
// expected SHA and a short fence on the binding for the subsequent deletion.
func withdrawMirrors(ctx context.Context, tx pgx.Tx, article, actor int64, action string) error {
	_, err := tx.Exec(ctx, `UPDATE editorial_jobs SET state='cancelled',lease_until=NULL,error=''
 WHERE article_id=$1 AND kind='mirror' AND mirror_action IN ('Publish','Update') AND state IN ('queued','failed')`, article)
	if err != nil {
		return err
	}
	// Each destination can have a different last publication. Never send
	// a title written while that destination was disabled to its repository.
	_, err = tx.Exec(ctx, `WITH bindings AS (
 UPDATE git_mirror_bindings SET event=event+1 WHERE article_id=$1
 RETURNING target,article_id,published_version,event), pending AS (
 INSERT INTO editorial_jobs(article_id,version,kind,lang,mirror_target,mirror_event,mirror_actor,mirror_action)
 SELECT article_id,published_version,'mirror','',target,event,$2,$3 FROM bindings RETURNING id)
 INSERT INTO job_outbox(job_id) SELECT id FROM pending`, article, actor, action)
	return err
}

// The same predicate runs before dispatch, on claim and immediately before
// push. A failed earlier operation blocks only its own destination/article.
const runnableMirror = `a.git_source IS NULL AND @mirrors::jsonb ? j.mirror_target
 AND EXISTS(SELECT FROM git_mirror_bindings b WHERE b.target=j.mirror_target AND b.article_id=j.article_id
    AND b.event>=j.mirror_event AND (b.push_until IS NULL OR b.push_until<=now() OR b.expected_event=j.mirror_event))
 AND (j.mirror_action IN ('Archive','Unpublish') OR
   (a.status='published' AND EXISTS(SELECT FROM git_mirror_authors p
    WHERE p.user_id=j.mirror_actor AND p.issuer=(@mirrors::jsonb->>j.mirror_target))))
 AND NOT EXISTS(SELECT FROM editorial_jobs earlier WHERE earlier.kind='mirror'
   AND earlier.article_id=j.article_id AND earlier.mirror_target=j.mirror_target
   AND earlier.mirror_event<j.mirror_event AND earlier.state IN ('queued','failed'))`

type mirrorEvent struct {
	target string
	event  int64
	change gitpublish.Change
}

// Recheck authorization and the live lease under a short row lock. If
// withdrawal wins the lock, there is no request. If the push wins, deletion
// waits out the bounded HTTP request even if this process crashes.
func (s *server) reservePush(ctx context.Context, c claim, e mirrorEvent, sha string) error {
	args := pgx.NamedArgs{"id": c.id, "lease": c.lease, "mirrors": s.mirrorIssuers(), "target": e.target,
		"event": e.event, "path": e.change.Path, "sha": sha, "name": e.change.Name, "email": e.change.Email,
		"fence": gitpublish.PushTimeout + 5*time.Second}
	tag, err := s.pool.Exec(ctx, `WITH current AS (
 SELECT j.article_id FROM editorial_jobs j JOIN articles a ON a.id=j.article_id
 WHERE j.id=@id AND j.lease_id=@lease AND j.state='queued' AND j.lease_until>clock_timestamp()
 AND j.mirror_target=@target AND j.mirror_event=@event AND `+runnableMirror+`
 AND (j.mirror_action IN ('Archive','Unpublish') OR EXISTS(SELECT FROM git_mirror_authors p
   WHERE p.user_id=j.mirror_actor AND p.issuer=(@mirrors::jsonb->>j.mirror_target)
   AND p.name=@name AND p.email=@email))
 FOR UPDATE OF j)
 UPDATE git_mirror_bindings b SET expected_sha=@sha,expected_event=@event,
 push_until=clock_timestamp()+@fence::interval
 FROM current WHERE b.target=@target AND b.article_id=current.article_id AND b.path=@path`, args)
	if err == nil && tag.RowsAffected() != 1 {
		return errLeaseLost
	}
	return err
}

func (s *server) mirrorJob(ctx context.Context, c claim) (jobResult, error) {
	var e mirrorEvent
	var slug, login string
	var d document.Document
	args := pgx.NamedArgs{"id": c.id, "lease": c.lease, "mirrors": s.mirrorIssuers()}
	change := &e.change
	err := s.pool.QueryRow(ctx, `SELECT j.mirror_target,j.mirror_event,j.mirror_action,
 coalesce(b.path,''),b.owned,b.expected_sha,coalesce(b.expected_event=j.mirror_event,false),
 a.slug,r.document,coalesce(p.login,''),coalesce(p.name,''),coalesce(p.email,'')
 FROM editorial_jobs j JOIN articles a ON a.id=j.article_id
 JOIN article_revisions r ON r.article_id=j.article_id AND r.version=j.version
 JOIN git_mirror_bindings b ON b.target=j.mirror_target AND b.article_id=j.article_id
 LEFT JOIN git_mirror_authors p ON p.issuer=(@mirrors::jsonb->>j.mirror_target) AND p.user_id=j.mirror_actor
 WHERE j.id=@id AND j.lease_id=@lease AND j.state='queued' AND j.lease_until>clock_timestamp() AND `+runnableMirror, args).
		Scan(&e.target, &e.event, &change.Operation, &change.Path, &change.Owned, &change.Expected, &change.SameEvent, &slug, &d, &login, &change.Name, &change.Email)
	if err == pgx.ErrNoRows {
		return jobResult{}, errLeaseLost
	}
	if err != nil {
		return jobResult{}, err
	}
	dest := s.git.mirrors[e.target]
	change.Title, change.URL = d.Title, s.Origin+"/article/"+slug
	if change.Operation == "Publish" || change.Operation == "Update" {
		change.Data, err = d.Export()
		if err != nil {
			return jobResult{failure: "Unable to export Markdown."}, nil
		}
		if change.Path == "" {
			if !gitpublish.ValidLogin(login) {
				return jobResult{failure: "Check the Git profile login."}, nil
			}
			path := dest.Directory + "/" + login + "/" + slug + ".md"
			err = s.pool.QueryRow(ctx, `UPDATE git_mirror_bindings SET path=coalesce(path,$3)
 WHERE target=$1 AND article_id=$2 RETURNING path`, e.target, c.Article, path).Scan(&change.Path)
			if err != nil {
				return jobResult{}, err
			}
		}
	} else if change.Path == "" || (!change.Owned && change.Expected == "") {
		// A cancelled, never-sent article must not touch the repository.
		return jobResult{save: func(context.Context, pgx.Tx) error { return nil }}, nil
	}
	request, cancel := context.WithTimeout(ctx, 110*time.Second)
	defer cancel()
	receipt, err := dest.Deliver(request, *change, func(sha string) error { return s.reservePush(request, c, e, sha) })
	switch err {
	case nil:
	case gitpublish.ErrTemporary, gitpublish.ErrAdvanced:
		return jobResult{failure: err.Error(), retry: true}, nil
	case gitpublish.ErrAccess, gitpublish.ErrProject, gitpublish.ErrBranch, gitpublish.ErrOccupied, gitpublish.ErrPath, gitpublish.ErrRejected, gitpublish.ErrRepository:
		return jobResult{failure: err.Error()}, nil
	default:
		if errors.Is(err, context.DeadlineExceeded) {
			return jobResult{failure: gitpublish.ErrTemporary.Error(), retry: true}, nil
		}
		return jobResult{}, err
	}
	return jobResult{save: func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `WITH complete AS (UPDATE editorial_jobs SET mirror_sha=$2 WHERE id=$1
 RETURNING article_id,mirror_target)
 UPDATE git_mirror_bindings b SET owned=b.owned OR $3,expected_sha='',expected_event=NULL,push_until=NULL
 FROM complete j WHERE j.mirror_target=b.target AND j.article_id=b.article_id`, c.id, receipt.SHA, receipt.Owned)
		return err
	}}, nil
}
