//go:build !windows

package tools

// Di host non-Windows: semua probe skip — pola hardening_windows.
// PARSER tetap dites di Linux dengan fixture (logika analisis tidak
// tertambat platform).

import "errors"

var errNeedsWindows = errors.New("butuh host Windows — live checks skip (parser dites via fixture)")

func probeServicePaths() (string, error)          { return "", errNeedsWindows }
func probeAlwaysInstallElevated() (string, error) { return "", errNeedsWindows }
func probeSchtasksList() (string, error)          { return "", errNeedsWindows }
func probeServicePerms() (string, error)          { return "", errNeedsWindows }
