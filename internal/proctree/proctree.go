// Package proctree mengelola proses subprocess milik aplikasi supaya
// SELURUH anak-cucunya ikut mati saat app menutup/cancel — satu
// implementasi untuk tiga konsumen: shell_run (tools), MCP stdio server,
// dan launcher driver browser (ADR 0005).
//
// Kontrak:
//
//	proctree.SetProcessGroup(cmd) // SEBELUM cmd.Start()
//	cmd.Start()
//	tree, err := proctree.New(cmd) // SESUDAH Start berhasil
//	...
//	tree.Kill()    // matikan seluruh group/job
//	tree.Release() // bila proses selesai normal (lepas handle)
package proctree

// Di Unix: process group sendiri (setpgid) + kill(-pid, SIGKILL) yang
// mengenai seluruh anggota group. Di Windows: Job Object dengan
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE — menutup handle job membunuh
// SELURUH proses di dalamnya, padanan langsung kill(-pgid).
//
// Catatan jujur soal race di Windows: proses harus sudah di-Start untuk
// bisa dimasukkan ke job, jadi ada jendela kecil di mana grandchildren
// bisa dibuat sebelum attach. Jendelanya jauh lebih kecil dibanding Unix
// (yang sama sekali tidak punya jaminan), dan bisa diperketat dengan
// CREATE_SUSPENDED + ResumeThread bila diperlukan.
