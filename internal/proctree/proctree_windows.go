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
// SESUDAH cmd.Start() berhasil. Bila ApplySandbox menyimpan policy
// untuk cmd ini, limit memori/CPU/proses dipasang pada Job Object.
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
	policy, hasPolicy := takeCmdPolicy(cmd)
	if hasPolicy && policy.MaxMemoryMB > 0 {
		bytes := uintptr(policy.MaxMemoryMB) << 20
		info.BasicLimitInformation.LimitFlags |= windows.JOB_OBJECT_LIMIT_JOB_MEMORY
		info.JobMemoryLimit = bytes
		info.BasicLimitInformation.LimitFlags |= windows.JOB_OBJECT_LIMIT_PROCESS_MEMORY
		info.ProcessMemoryLimit = bytes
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
	if hasPolicy && policy.MaxCPUPercent > 0 {
		applyCPURate(job, policy.MaxCPUPercent)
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

// jobObjectCPURateControlInfo = JOBOBJECT_CPU_RATE_CONTROL_INFORMATION.
type jobObjectCPURateControlInfo struct {
	ControlFlags uint32
	CPURate      uint32
}

const (
	jobCPUControlEnable       = 0x1
	jobCPUControlHardCap      = 0x4
	jobObjectCPURateInfoClass = 15
)

// applyCPURate membatasi CPU job ke persentase MaxCPUPercent (0-100).
func applyCPURate(job windows.Handle, percent int) {
	if percent <= 0 || percent > 100 {
		return
	}
	info := jobObjectCPURateControlInfo{
		ControlFlags: jobCPUControlEnable | jobCPUControlHardCap,
		CPURate:      uint32(percent * 100), // dalam 1/100 persen
	}
	_, _ = windows.SetInformationJobObject(
		job,
		jobObjectCPURateInfoClass,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	)
}

// Kill menutup job sehingga seluruh isinya mati, lalu memastikan proses
// utama ikut mati bila somehow masih hidup.
func (t *Tree) Kill() error {
	if t == nil {
		return nil
	}
	if t.job != 0 {
		windows.CloseHandle(t.job)
		t.job = 0
	}
	if t.cmd != nil && t.cmd.Process != nil {
		if err := t.cmd.Process.Kill(); err != nil && err != windows.ERROR_PROCESS_ABORTED {
			return err
		}
	}
	return nil
}

// Release menutup handle job tanpa membunuh isinya (dipanggil setelah
// proses selesai normal).
func (t *Tree) Release() {
	if t == nil || t.job == 0 {
		return
	}
	windows.CloseHandle(t.job)
	t.job = 0
}
