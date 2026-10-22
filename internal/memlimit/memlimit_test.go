package memlimit

import (
	"testing"
)

func TestTotalMemoryReadsProcMeminfo(t *testing.T) {
	total, ok := totalMemory()
	if !ok {
		t.Skip("platform tanpa /proc/meminfo")
	}
	if total < 64<<20 {
		t.Errorf("total memory = %d, tidak masuk akal", total)
	}
}

func TestApplyRespectsUserEnv(t *testing.T) {
	t.Setenv("GOMEMLIMIT", "1GiB")
	if got := Apply(); got != 0 {
		t.Errorf("Apply = %d, want 0 — GOMEMLIMIT user tidak boleh ditimpa", got)
	}
}

func TestApplyClampsToFloorAndCeiling(t *testing.T) {
	t.Setenv("GOMEMLIMIT", "")
	total, ok := totalMemory()
	if !ok {
		t.Skip("platform tanpa /proc/meminfo")
	}
	got := Apply()
	if got < floor || got > ceiling {
		t.Errorf("Apply = %d, want dalam [%d, %d]", got, floor, ceiling)
	}
	if want := total / 100 * share; want >= floor && want <= ceiling && got != want {
		t.Errorf("Apply = %d, want %d (60%% dari RAM)", got, want)
	}
}
