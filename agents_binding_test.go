package main

import (
	"testing"
	"time"
)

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

	waitForModeSeq := func(want uint64) {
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
	waitForModeSeq(1)

	second := make(chan result, 1)
	go func() {
		mode, err := app.AgentModeSet(convID, "cautious")
		second <- result{mode: mode, err: err}
	}()
	waitForModeSeq(2)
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
