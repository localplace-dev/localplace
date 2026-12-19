package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestReviewRunner(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	t.Setenv("LOCALPLACE_HOME", t.TempDir())
	repo := t.TempDir()
	run(t, repo, "git", "init", "-q", "-b", "main")
	run(t, repo, "git", "-c", "user.email=a@b", "-c", "user.name=a", "commit", "-q", "--allow-empty", "-m", "base")
	run(t, repo, "git", "branch", "lane/fast")
	v := &savedVersion{ID: versionID(repo, "fast"), Root: repo, Name: "fast", Branch: "lane/fast", Ready: readyInfo{Summary: "Faster checkout", When: time.Now().UnixMilli()}}
	if err := saveVersion(v); err != nil {
		t.Fatal(err)
	}
	wait := func() {
		deadline := time.Now().Add(10 * time.Second)
		for asker.running("review:"+v.ID) && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(50 * time.Millisecond) // the end is recorded just after
	}

	// Off: no reviewer, even with asks on.
	saveRunner(runnerConfig{On: true, Command: "true"})
	asker.reviewTick()
	if loadReviewRun(v.ID) != nil {
		t.Fatal("started while off")
	}

	// On: the app's loop starts one reviewer, in the project, told it's a
	// reviewer of this version.
	saveRunner(runnerConfig{Review: true, Command: `echo "role=$LOCALPLACE_ROLE"; echo "$LOCALPLACE_PROMPT" | head -3; sleep 0.3`})
	old := runnerEvery
	runnerEvery = 20 * time.Millisecond
	quit := make(chan struct{})
	go asker.loop(quit)
	for i := 0; i < 100 && loadReviewRun(v.ID) == nil; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	close(quit)
	runnerEvery = old
	if loadReviewRun(v.ID) == nil {
		t.Fatal("the app loop should have started a reviewer")
	}
	asker.reviewTick() // never twice
	wait()
	rr := loadReviewRun(v.ID)
	if rr == nil || rr.Run.Ended == 0 || rr.Run.Exit != "finished without leaving a review" || rr.Commit == "" {
		t.Fatalf("run: %+v", rr)
	}
	log, err := reviewLog(v.ID)
	if err != nil || !strings.Contains(log, "role=reviewer") || !strings.Contains(log, "You are a reviewer") || !strings.Contains(log, "lane/fast") {
		t.Fatalf("log: %v\n%s", err, log)
	}
	if info := reviewRunsFor()[v.ID]; info.Running || info.Exit == "" {
		t.Fatalf("app info: %+v", info)
	}

	// Same commit: not again.
	asker.reviewTick()
	if asker.running("review:" + v.ID) {
		t.Fatal("one review run per commit")
	}

	// A new commit (sent back, made ready again) that an agent already
	// reviewed by hand: no run. One nobody reviewed: a run.
	run(t, repo, "git", "-c", "user.email=a@b", "-c", "user.name=a", "commit", "-q", "--allow-empty", "-m", "second")
	run(t, repo, "git", "branch", "-f", "lane/fast", "HEAD")
	head, _ := git(repo, "rev-parse", "--short", "refs/heads/lane/fast")
	addReview(v.ID, review{By: "Codex", Verdict: "good", Notes: "ok", Commit: head})
	asker.reviewTick()
	if asker.running("review:" + v.ID) {
		t.Fatal("already reviewed at this commit")
	}
	dropReviews(v.ID) // you decided: reviews and the run record go
	if loadReviewRun(v.ID) != nil {
		t.Fatal("run record should go with the reviews")
	}
	saveRunner(runnerConfig{Review: true, Command: "sleep 30"})
	asker.reviewTick()
	if !asker.running("review:" + v.ID) {
		t.Fatal("a new commit gets a review")
	}
	dropReviews(v.ID) // deciding stops a running reviewer
	if asker.running("review:" + v.ID) {
		t.Fatal("deciding should stop the reviewer")
	}

	// A decided version isn't reviewed.
	v.Verdict = "picked"
	saveVersion(v)
	asker.reviewTick()
	if asker.running("review:" + v.ID) {
		t.Fatal("decided versions aren't waiting")
	}
	if _, err := reviewLog("../x"); err == nil {
		t.Fatal("ids are checked")
	}
}

func TestReviewerName(t *testing.T) {
	s := &mcpServer{client: "claude-code"}
	if s.clientName() != "Claude Code" {
		t.Fatal(s.clientName())
	}
	t.Setenv("LOCALPLACE_ROLE", "reviewer")
	if s.clientName() != "Claude Code reviewer" {
		t.Fatal(s.clientName())
	}
	os.Unsetenv("LOCALPLACE_ROLE")
}
