package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestSceneAIDurableReceiptRetention(t *testing.T) {
	db := schemaTestDB(t)
	if err := studioMigrate(db); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	hash := strings.Repeat("a", 64)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < sceneAIReceiptLimit; i++ {
		id := fmt.Sprintf("%032x", i+1)
		expires := now.Add(time.Hour).Unix()
		if i == 0 {
			expires = now.Add(-time.Hour).Unix()
		}
		if _, err = tx.Exec("INSERT INTO studio_scene_ai_receipts VALUES(?,?,?,?,?,?,?,?)", id, "f", 1, 2, "applied", expires, hash, hash); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{strings.Repeat("f", 32), strings.Repeat("e", 32)} {
		tx, err = db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if problem := sceneAIPersistApply(tx, id, StudioFactory{ID: "f", Revision: 2}, []byte("fixture"), hash, now); problem != nil {
			tx.Rollback()
			t.Fatal(problem)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
		d, known, e := sceneAIReadDurable(db, "f", id, now)
		if e != nil || !known || d.state != "applied" || d.expiresAt != now.Add(sceneAIReceiptTTL).Unix() {
			t.Fatal(d, known, e)
		}
	}
	var n int
	if err = db.QueryRow("SELECT count(*) FROM studio_scene_ai_receipts").Scan(&n); err != nil || n != sceneAIReceiptLimit {
		t.Fatal("retention bound", n, err)
	}
	for _, id := range []string{fmt.Sprintf("%032x", 1), fmt.Sprintf("%032x", 2)} {
		if _, known, e := sceneAIReadDurable(db, "f", id, now); e != nil || known {
			t.Fatal("expected expired/evicted unknown", id, known, e)
		}
	}
	id := strings.Repeat("e", 32)
	if _, known, e := sceneAIReadDurable(db, "other-factory", id, now); e != nil || known {
		t.Fatal("receipt escaped factory scope")
	}
	if _, known, e := sceneAIReadDurable(db, "f", id, now.Add(sceneAIReceiptTTL+time.Second)); e != nil || known {
		t.Fatal("expired read should be unknown")
	}
	tx, err = db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if problem := sceneAIPersistApply(tx, id, StudioFactory{ID: "f", Revision: 2}, []byte("fixture"), hash, now); problem == nil || problem.status != 409 {
		tx.Rollback()
		t.Fatal("duplicate receipt accepted", problem)
	}
	tx.Rollback()
}
