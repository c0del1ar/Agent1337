package main

import (
	"context"
	"testing"
	"time"
)

func waitForModeSeq(t *testing.T, app *App, want uint64) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		app.modeMu.Lock()
		got := app.modeSeq
		app.modeMu.Unlock()
		if got >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("modeSeq did not reach %d (last %d)", want, got)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestAgentModeSetRoundTrip(t *testing.T) {
	app := newWorkspaceTestApp(t)
	got, err := app.AgentModeSet("conv_mode_roundtrip", "full")
	if err != nil {
		t.Fatalf("AgentModeSet full: %v", err)
	}
	if got != "full" {
		t.Fatalf("AgentModeSet = %q, want full", got)
	}
	mode, err := app.AgentModeGet("conv_mode_roundtrip")
	if err != nil || mode != "full" {
		t.Fatalf("AgentModeGet = %q/%v, want full", mode, err)
	}

	got, err = app.AgentModeSet("conv_mode_roundtrip", "standard")
	if err != nil {
		t.Fatalf("AgentModeSet standard: %v", err)
	}
	if got != "standard" {
		t.Fatalf("AgentModeSet = %q, want standard", got)
	}
	mode, err = app.AgentModeGet("conv_mode_roundtrip")
	if err != nil || mode != "standard" {
		t.Fatalf("AgentModeGet = %q/%v, want standard", mode, err)
	}
}

func TestAgentModeSetLatestArrivalWinsWhenOlderCallWaits(t *testing.T) {
	app := newWorkspaceTestApp(t)
	const convID = "conv_mode_race"
	lock := app.conversationModeLock(convID)
	lock.Lock()

	type result struct {
		mode string
		err  error
	}
	first := make(chan result, 1)
	go func() {
		mode, err := app.AgentModeSet(convID, "full")
		first <- result{mode: mode, err: err}
	}()

	waitForModeSeq(t, app, 1)

	second := make(chan result, 1)
	go func() {
		mode, err := app.AgentModeSet(convID, "cautious")
		second <- result{mode: mode, err: err}
	}()
	waitForModeSeq(t, app, 2)
	lock.Unlock()

	for _, ch := range []chan result{first, second} {
		select {
		case res := <-ch:
			if res.err != nil {
				t.Fatalf("AgentModeSet error: %v", res.err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("AgentModeSet did not return")
		}
	}

	mode, err := app.AgentModeGet(convID)
	if err != nil {
		t.Fatalf("AgentModeGet: %v", err)
	}
	if mode != "cautious" {
		t.Fatalf("final mode = %q, want latest cautious", mode)
	}
}

func TestAgentModeSetNewerFailureDoesNotLetOlderQueuedCallWrite(t *testing.T) {
	app := newWorkspaceTestApp(t)
	const convID = "conv_mode_newer_failure"
	if _, err := app.AgentModeSet(convID, "standard"); err != nil {
		t.Fatalf("initial AgentModeSet: %v", err)
	}

	// Paksa setiap write setelah ini gagal (context canceled) tanpa
	// menutup DB, supaya nilai yang benar-benar tersimpan bisa dibaca.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	app.ctx = ctx

	lock := app.conversationModeLock(convID)
	lock.Lock()

	type result struct {
		mode string
		err  error
	}
	older := make(chan result, 1)
	go func() {
		mode, err := app.AgentModeSet(convID, "full")
		older <- result{mode: mode, err: err}
	}()
	waitForModeSeq(t, app, 2)

	newer := make(chan result, 1)
	go func() {
		mode, err := app.AgentModeSet(convID, "cautious")
		newer <- result{mode: mode, err: err}
	}()
	waitForModeSeq(t, app, 3)
	lock.Unlock()

	select {
	case res := <-older:
		if res.err != nil {
			t.Fatalf("older superseded call error: %v", res.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("older AgentModeSet did not return")
	}
	select {
	case res := <-newer:
		if res.err == nil {
			t.Fatalf("newer AgentModeSet = %q, want error from canceled context", res.mode)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("newer AgentModeSet did not return")
	}

	raw, ok, err := app.db.GetSetting(context.Background(), "agent.mode."+convID)
	if err != nil {
		t.Fatalf("GetSetting: %v", err)
	}
	if !ok {
		t.Fatal("persisted mode setting missing")
	}
	if got := unquoteSetting(raw); got != "standard" {
		t.Fatalf("persisted mode = %q, want standard (older queued write must be skipped)", got)
	}
}

func TestAgentModeSetDifferentConversationsAreIndependent(t *testing.T) {
	app := newWorkspaceTestApp(t)

	lockA := app.conversationModeLock("conv_mode_independent_a")
	lockA.Lock()

	type result struct {
		mode string
		err  error
	}
	doneA := make(chan result, 1)
	go func() {
		mode, err := app.AgentModeSet("conv_mode_independent_a", "full")
		doneA <- result{mode: mode, err: err}
	}()
	waitForModeSeq(t, app, 1)

	// B harus selesai walau A masih menunggu lock conversation-nya.
	doneB := make(chan result, 1)
	go func() {
		mode, err := app.AgentModeSet("conv_mode_independent_b", "cautious")
		doneB <- result{mode: mode, err: err}
	}()
	select {
	case res := <-doneB:
		if res.err != nil {
			t.Fatalf("AgentModeSet B: %v", res.err)
		}
		if res.mode != "cautious" {
			t.Fatalf("AgentModeSet B = %q, want cautious", res.mode)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("AgentModeSet for another conversation was blocked")
	}

	lockA.Unlock()
	select {
	case res := <-doneA:
		if res.err != nil {
			t.Fatalf("AgentModeSet A: %v", res.err)
		}
		if res.mode != "full" {
			t.Fatalf("AgentModeSet A = %q, want full", res.mode)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("AgentModeSet A did not return")
	}

	modeA, err := app.AgentModeGet("conv_mode_independent_a")
	if err != nil || modeA != "full" {
		t.Fatalf("AgentModeGet A = %q/%v, want full", modeA, err)
	}
	modeB, err := app.AgentModeGet("conv_mode_independent_b")
	if err != nil || modeB != "cautious" {
		t.Fatalf("AgentModeGet B = %q/%v, want cautious", modeB, err)
	}
}
