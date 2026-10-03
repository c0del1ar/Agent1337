//go:build !windows

package tools

// Di host non-Windows: semua check "skip" — template yang jujur untuk
// report, bukan hasil palsu. (Hasil asli butuh registry Windows; jalankan
// tool ini di host Windows untuk nilai nyata.)

func runWindowsCheck(c winCheck) (string, string) {
	return "skip", "butuh host Windows — remediasi: " + c.Remediation
}
