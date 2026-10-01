package store

import (
	"context"
	"testing"
)

func TestScopeAddMergeOverlap(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()

	entries, err := d.AddScope(ctx, "10.0.0.0/24")
	if err != nil || len(entries) != 1 {
		t.Fatalf("AddScope: %v %v", entries, err)
	}
	// Subnet di dalam /24 → tidak menambah entry baru.
	entries, err = d.AddScope(ctx, "10.0.0.0/28")
	if err != nil || len(entries) != 1 {
		t.Fatalf("subnet tercakup: %v %v", entries, err)
	}
	// CIDR lebih besar mencakup /24 → /24 dihapus, diganti /16.
	entries, err = d.AddScope(ctx, "10.0.0.0/16")
	if err != nil || len(entries) != 1 || entries[0].CIDR != "10.0.0.0/16" {
		t.Fatalf("supernet: %+v %v", entries, err)
	}
	// Disjoint → bertambah.
	entries, err = d.AddScope(ctx, "192.168.0.0/24")
	if err != nil || len(entries) != 2 {
		t.Fatalf("disjoint: %+v %v", entries, err)
	}
	// Duplikat → no-op.
	entries, _ = d.AddScope(ctx, "192.168.0.0/24")
	if len(entries) != 2 {
		t.Fatalf("duplikat: %+v", entries)
	}
	// Remove.
	if err := d.RemoveScope(ctx, entries[0].ID); err != nil {
		t.Fatalf("RemoveScope: %v", err)
	}
	entries, _ = d.ListScope(ctx)
	if len(entries) != 1 {
		t.Fatalf("setelah remove: %+v", entries)
	}
	if _, err := d.AddScope(ctx, "not-a-cidr"); err == nil {
		t.Fatal("CIDR tidak valid harus ditolak")
	}
}
