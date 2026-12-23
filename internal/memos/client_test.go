package memos_test

import (
	"context"
	"errors"
	"testing"

	"memos-book-club/internal/memos"
)

func TestSignIn_CreatesPAT(t *testing.T) {
	fake := newFakeMemos()
	srv := fake.Server()
	defer srv.Close()

	client, err := memos.NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	user, sessionTok, err := client.SignIn(ctx, "steven", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if user.Name != "users/1" {
		t.Errorf("user name = %q", user.Name)
	}
	if sessionTok == "" {
		t.Fatal("expected session token from signin")
	}

	pat, err := client.CreatePAT(ctx, sessionTok, user.Name, "Memos Book Club")
	if err != nil {
		t.Fatal(err)
	}
	if pat.Token == "" {
		t.Fatal("expected PAT token")
	}

	// Validate the PAT works with /me.
	me, err := client.Me(ctx, pat.Token)
	if err != nil {
		t.Fatal(err)
	}
	if me.Name != "users/1" {
		t.Errorf("me = %+v", me)
	}

	// Revoke it.
	if err := client.RevokePAT(ctx, sessionTok, pat.Name); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Me(ctx, pat.Token); err == nil {
		t.Error("PAT should be invalid after revocation")
	}
}

func TestSignIn_RejectsWrongPassword(t *testing.T) {
	fake := newFakeMemos()
	srv := fake.Server()
	defer srv.Close()

	client, _ := memos.NewClient(srv.URL, nil)
	_, _, err := client.SignIn(context.Background(), "steven", "wrong")
	if !errors.Is(err, memos.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}
}

func TestSpaces(t *testing.T) {
	fake := newFakeMemos()
	srv := fake.Server()
	defer srv.Close()

	client, _ := memos.NewClient(srv.URL, nil)
	ctx := context.Background()

	// Get a valid PAT.
	u, sessTok, _ := client.SignIn(ctx, "steven", "secret")
	pat, _ := client.CreatePAT(ctx, sessTok, u.Name, "Memos Book Club")

	sp, err := client.CreateSpace(ctx, pat.Token, "Books", "My books")
	if err != nil {
		t.Fatal(err)
	}
	if sp.Title != "Books" {
		t.Errorf("title = %q", sp.Title)
	}

	list, err := client.ListSpaces(ctx, pat.Token)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Errorf("expected 1 space, got %d", len(list))
	}

	updated, err := client.PatchSpace(ctx, pat.Token, sp.Name, "Reading", "all the books")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Title != "Reading" {
		t.Errorf("title after patch = %q", updated.Title)
	}
}
