package app

import (
	"context"
	"embed"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/store/db"
)

//go:embed examples/*.md
var examples embed.FS

var demoUsers = [][4]string{
	{"alex", "Alex Morgan", "Platform engineer", "admin"},
	{"maya", "Maya Chen", "Infrastructure engineer", "author"},
	{"noah", "Noah Brooks", "Database engineer", "author"},
	{"elena", "Elena Rossi", "Frontend engineer", "author"},
	{"lev", "Lev Kim", "Site reliability engineer", "author"},
	{"sam", "Sam Taylor", "Product designer", "member"},
}

func (s *server) seed(ctx context.Context) error {
	var done bool
	if err := s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM identities WHERE issuer='demo')").Scan(&done); err != nil || done {
		return err
	}
	var ids []int64
	// Startup must not send the bundled demo corpus to external providers.
	seed := &server{pool: s.pool}
	for _, profile := range demoUsers {
		uid, err := s.q.AddUser(ctx, db.AddUserParams{Name: profile[1], Role: profile[3]})
		if err != nil {
			return err
		}
		ids = append(ids, uid)
		if err = s.q.UpdateBio(ctx, db.UpdateBioParams{ID: uid, Bio: profile[2]}); err != nil {
			return err
		}
		if err = s.q.LinkIdentity(ctx, db.LinkIdentityParams{UserID: uid, Issuer: "demo", Subject: profile[0]}); err != nil {
			return err
		}
	}
	for i, author := range []int{1, 2, 3, 4, 1, 2} {
		b, err := examples.ReadFile(fmt.Sprintf("examples/%d.md", i+1))
		if err != nil {
			return err
		}
		d, err := document.Parse(string(b))
		if err != nil {
			return err
		}
		a, err := seed.persist(ctx, ids[author], "", submission{Document: d, Status: "published"})
		if err != nil {
			return err
		}
		err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			if _, e := tx.Exec(ctx, "UPDATE articles SET published_at=$2 WHERE id=$1", a.ID, time.Now().Add(-time.Duration(2+8*i)*time.Hour)); e != nil {
				return e
			}
			if !s.Social {
				return nil
			}
			for j, uid := range ids[1:] {
				if uid == ids[author] || j == i%4 {
					continue
				}
				if _, e := tx.Exec(ctx, "INSERT INTO votes VALUES($1,$2)", a.ID, uid); e != nil {
					return e
				}
				if _, e := tx.Exec(ctx, "INSERT INTO reputation_events(voter,article_id,delta) VALUES($1,$2,1)", uid, a.ID); e != nil {
					return e
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		if s.Comments && i < 3 {
			msg := []string{"How do you handle the warm-up period for a new node pool?", "Checking the rows removed by the filter helped us find a similar issue.", "Checking the URL on back navigation caught a subtle bug in our filters."}[i]
			if _, err = s.pool.Exec(ctx, "INSERT INTO comments(article_id,author_id,body) VALUES($1,$2,$3)", a.ID, ids[4], msg); err != nil {
				return err
			}
		}
	}
	if !s.Social {
		return nil
	}
	_, err := s.pool.Exec(ctx, "INSERT INTO tag_follows VALUES ($1,'kubernetes'),($1,'go'),($1,'postgresql')", ids[0])
	return err
}
