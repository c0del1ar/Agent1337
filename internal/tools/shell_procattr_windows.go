//go:build windows

package tools

import (
	"fmt"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Di Windows tidak ada process group; padanannya adalah Job Object dengan
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE — menutup handle job akan membunuh
// SELURUH proses di dalamnya, persis seperti kill(-pgid) di Unix.
//
// Catatan jujur soal race: proses harus sudah di-Start untuk bisa
// dimasukkan ke job, jadi ada jendela kecil di mana grandchildren bisa
// dibuat sebelum attach. Jendelanya jauh lebih kecil dibanding Unix (yang
// sama sekali tidak punya jaminan), dan bisa diperketat dengan
// CREATE_SUSPENDED + ResumeThread bila diperlukan.

// setProcessGroup tidak melakukan apa-apa di Windows; penggantinya adalah
// Job Object yang dipasang newProcessTree setelah Start.
func setProcessGroup(cmd *exec.Cmd) {}

// processTree memegang job + proses yang dirangkainya.
type processTree struct {
	cmd *exec.Cmd
	job windows.Handle
}

// newProcessTree membuat job lalu memasukkan cmd ke dalamnya. WAJIB
// dipanggil SESUDAH cmd.Start() berhasil.
func newProcessTree(cmd *exec.Cmd) (*processTree, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("shell: CreateJobObject: %w", err)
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
		return nil, fmt.Errorf("shell: SetInformationJobObject: %w", err)
	}

	pt := &processTree{cmd: cmd, job: job}
	handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		windows.CloseHandle(job)
		return nil, fmt.Errorf("shell: OpenProcess: %w", err)
	}
	defer windows.CloseHandle(handle)
	if err := windows.AssignProcessToJobObject(job, handle); err != nil {
		windows.CloseHandle(job)
		return nil, fmt.Errorf("shell: AssignProcessToJobObject: %w", err)
	}
	return pt, nil
}

// kill menutup job sehingga seluruh isinya mati, lalu memastikan proses
// utama ikut mati bila somehow masih hidup.
func (pt *processTree) kill() error {
	if pt == nil {
		return nil
	}
	if pt.job != 0 {
		windows.CloseHandle(pt.job) // KILL_ON_JOB_CLOSE melakukan sisanya
		pt.job = 0
	}
	if pt.cmd != nil && pt.cmd.Process != nil {
		_ = pt.cmd.Process.Kill()
	}
	return nil
}

// release menutup job tanpa membunuh (dipanggil setelah proses selesai
// normal, agar handle tidak bocor).
func (pt *processTree) release() {
	if pt != nil && pt.job != 0 {
		windows.CloseHandle(pt.job)
		pt.job = 0
	}
}
