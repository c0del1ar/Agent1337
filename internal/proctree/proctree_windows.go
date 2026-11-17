//go:build windows

package proctree

import (
	"fmt"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SetProcessGroup tidak melakukan apa-apa di Windows; penggantinya adalah
// Job Object yang dipasang New setelah Start.
func SetProcessGroup(cmd *exec.Cmd) {}

// Tree memegang job + proses yang dirangkainya.
type Tree struct {
	cmd *exec.Cmd
	job windows.Handle
}

// New membuat job lalu memasukkan cmd ke dalamnya. WAJIB dipanggil
// SESUDAH cmd.Start() berhasil.
func New(cmd *exec.Cmd) (*Tree, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("proctree: CreateJobObject: %w", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		windows.CloseHandle(job)
		return nil, fmt.Errorf("proctree: SetInformationJobObject: %w", err)
	}

	t := &Tree{cmd: cmd, job: job}
	handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		windows.CloseHandle(job)
		return nil, fmt.Errorf("proctree: OpenProcess: %w", err)
	}
	defer windows.CloseHandle(handle)
	if err := windows.AssignProcessToJobObject(job, handle); err != nil {
		windows.CloseHandle(job)
		return nil, fmt.Errorf("proctree: AssignProcessToJobObject: %w", err)
	}
	return t, nil
}

// Kill menutup job sehingga seluruh isinya mati, lalu memastikan proses
// utama ikut mati bila somehow masih hidup.
func (t *Tree) Kill() error {
	if t == nil {
		return nil
	}
	if t.job != 0 {
		windows.CloseHandle(t.job) // KILL_ON_JOB_CLOSE melakukan sisanya
		t.job = 0
	}
	if t.cmd != nil && t.cmd.Process != nil {
		_ = t.cmd.Process.Kill()
	}
	return nil
}

// Release menutup job tanpa membunuh (dipanggil setelah proses selesai
// normal, agar handle tidak bocor).
func (t *Tree) Release() {
	if t != nil && t.job != 0 {
		windows.CloseHandle(t.job)
		t.job = 0
	}
}
