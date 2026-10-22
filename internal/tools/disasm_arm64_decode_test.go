package tools

// Test ARM64 di disasm_view: lebar instruksi tetap 4 byte, sintaks GNU,
// resync 4 byte, dan deteksi ELF EM_AARCH64 / PE machine 0xAA64.

import (
	"debug/elf"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
	"golang.org/x/arch/arm64/arm64asm"
)

// Instruksi ARM64 yang dipakai sebagai vektor. Encoding-nya tetap
// (tidak tergantung assembler), jadi aman dijadikan patokan byte.
var (
	a64MovX0One = []byte{0x20, 0x00, 0x80, 0xd2} // mov x0, #0x1
	a64Add      = []byte{0x20, 0x00, 0x02, 0x8b} // add x0, x1, x2
	a64Ldr      = []byte{0x20, 0x00, 0x40, 0xf9} // ldr x0, [x1]
	a64Stp      = []byte{0xfd, 0x7b, 0xbf, 0xa9} // stp x29, x30, [sp, #-16]!
	a64BL       = []byte{0x02, 0x00, 0x00, 0x94} // bl .+0x8
	a64BEq      = []byte{0x40, 0x00, 0x00, 0x54} // b.eq .+0x8
	a64B        = []byte{0x02, 0x00, 0x00, 0x14} // b .+0x8
	a64BR       = []byte{0x00, 0x00, 0x1f, 0xd6} // br x0
	a64Ret      = []byte{0xc0, 0x03, 0x5f, 0xd6} // ret
	a64Bad      = []byte{0x00, 0x00, 0x00, 0x00} // tidak bisa didekode
)

func catBytes(chunks ...[]byte) []byte {
	var out []byte
	for _, c := range chunks {
		out = append(out, c...)
	}
	return out
}

// TestDisasmARM64Syntax: mnemonic keluar dalam sintaks GNU, bukan gaya
// `MOV X0, #0x1` milik String().
func TestDisasmARM64Syntax(t *testing.T) {
	fn := disasmARM64Function("f", 0x1000, catBytes(a64MovX0One, a64Add, a64Ldr, a64Stp), 8)
	if len(fn.Instr) != 4 {
		t.Fatalf("instruksi = %d, ingin 4: %v", len(fn.Instr), fn.Instr)
	}
	want := []string{
		"0x1000: mov x0, #0x1",
		"0x1004: add x0, x1, x2",
		"0x1008: ldr x0, [x1]",
		"0x100c: stp x29, x30, [sp,#-16]!",
	}
	for i, w := range want {
		if fn.Instr[i] != w {
			t.Errorf("instr[%d] = %q, ingin %q", i, fn.Instr[i], w)
		}
	}
}

// TestDisasmARM64Resync: word rusak dilewati 4 byte, bukan 1, sehingga
// instruksi sesudahnya tetap sejajar.
func TestDisasmARM64Resync(t *testing.T) {
	fn := disasmARM64Function("f", 0, catBytes(a64MovX0One, a64Bad, a64Add), 8)
	if len(fn.Instr) != 2 {
		t.Fatalf("instruksi = %d, ingin 2 (word rusak dilewati): %v", len(fn.Instr), fn.Instr)
	}
	if !strings.HasSuffix(fn.Instr[1], "add x0, x1, x2") {
		t.Errorf("instr[1] = %q — resync tidak 4 byte", fn.Instr[1])
	}
	if !strings.HasPrefix(fn.Instr[1], "0x8: ") {
		t.Errorf("alamat instr[1] = %q, ingin 0x8", fn.Instr[1])
	}
}

// TestDisasmARM64Stop: ret/b/br mengakhiri sweep; bl dan b.<cond> tidak.
func TestDisasmARM64Stop(t *testing.T) {
	cases := []struct {
		name  string
		ins   []byte
		stops bool
	}{
		{"ret", a64Ret, true},
		{"b", a64B, true},
		{"br", a64BR, true},
		{"bl", a64BL, false},
		{"b.eq", a64BEq, false},
		{"mov", a64MovX0One, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Satu instruksi uji diikuti instruksi lain yang harus tetap
			// muncul bila sweep tidak berhenti.
			code := catBytes(tc.ins, a64MovX0One, a64Ret)
			fn := disasmARM64Function("f", 0, code, 16)
			if tc.stops && len(fn.Instr) != 1 {
				t.Errorf("instruksi = %d, ingin berhenti setelah 1: %v", len(fn.Instr), fn.Instr)
			}
			if !tc.stops && len(fn.Instr) < 2 {
				t.Errorf("instruksi = %d, ingin lanjut melewati %s: %v", len(fn.Instr), tc.name, fn.Instr)
			}
		})
	}
}

// TestDisasmARM64PartialTail: sisa byte < 4 tidak didekode dan tidak
// membuat panic.
func TestDisasmARM64PartialTail(t *testing.T) {
	fn := disasmARM64Function("f", 0, catBytes(a64Ret, []byte{0x1f, 0x20, 0x03}), 8)
	if len(fn.Instr) != 1 {
		t.Errorf("instruksi = %d, ingin 1: %v", len(fn.Instr), fn.Instr)
	}
}

// TestDisasmARM64OnELFFixture: ELF linux/arm64 asli — simbol main.main
// ter-dekode dengan mode arm64.
func TestDisasmARM64OnELFFixture(t *testing.T) {
	fixture := buildFixtureArch(t, "linux", "arm64")
	dir := t.TempDir()
	out, err := DisasmView().Run(testCtx(), registry.Input{
		Params:  map[string]any{"sample": fixture, "max_funcs": int64(8), "filter": `main\.`},
		Workdir: dir,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.Summary.Counters["instructions"] == 0 {
		t.Fatal("tidak ada instruksi ter-dekode")
	}
	b, err := os.ReadFile(filepath.Join(dir, "disasm.json"))
	if err != nil {
		t.Fatalf("read disasm.json: %v", err)
	}
	rep := string(b)
	for _, want := range []string{`"mode": "arm64"`, "main.main"} {
		if !strings.Contains(rep, want) {
			t.Errorf("disasm.json tidak memuat %q", want)
		}
	}
	// Sintaks GNU: operand huruf kecil.
	if !strings.Contains(rep, "mov x") && !strings.Contains(rep, "ret") {
		t.Errorf("tidak ada mnemonic ARM64 yang dikenali: %s", rep[:min(400, len(rep))])
	}
}

// TestDisasmARM64OnPEFixture: PE windows/arm64 asli — machine 0xAA64
// dikenali lewat entry point.
func TestDisasmARM64OnPEFixture(t *testing.T) {
	fixture := buildFixtureArch(t, "windows", "arm64")
	dir := t.TempDir()
	out, err := DisasmView().Run(testCtx(), registry.Input{
		Params:  map[string]any{"sample": fixture},
		Workdir: dir,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.Summary.Counters["instructions"] == 0 {
		t.Fatal("tidak ada instruksi ter-dekode")
	}
	b, err := os.ReadFile(filepath.Join(dir, "disasm.json"))
	if err != nil {
		t.Fatalf("read disasm.json: %v", err)
	}
	if !strings.Contains(string(b), `"mode": "arm64"`) {
		t.Errorf("disasm.json tidak melaporkan mode arm64")
	}
}

// TestDisasmARM64TerminalOpCodes: pastikan op terminal yang dipakai
// benar-benar ada di tabel arm64asm (bukan nama yang salah ketik).
func TestDisasmARM64TerminalOpCodes(t *testing.T) {
	for _, op := range []arm64asm.Op{arm64asm.RET, arm64asm.BR, arm64asm.ERET} {
		if op.String() == "" || strings.HasPrefix(op.String(), "Op(") {
			t.Errorf("op %d tidak ada di tabel arm64asm", int(op))
		}
	}
}

// TestDisasmModeSelection: machine yang didukung dipetakan ke mode yang
// benar; yang tidak didukung ditolak dengan pesan yang menyebut machine.
func TestDisasmModeSelection(t *testing.T) {
	elfCases := []struct {
		name    string
		machine elf.Machine
		data    elf.Data
		want    string
		wantErr bool
	}{
		{"amd64", elf.EM_X86_64, elf.ELFDATA2LSB, "x86-64", false},
		{"386", elf.EM_386, elf.ELFDATA2LSB, "x86-32", false},
		{"aarch64-le", elf.EM_AARCH64, elf.ELFDATA2LSB, "arm64", false},
		{"aarch64-be", elf.EM_AARCH64, elf.ELFDATA2MSB, "", true},
		{"riscv", elf.EM_RISCV, elf.ELFDATA2LSB, "", true},
	}
	for _, tc := range elfCases {
		t.Run("elf/"+tc.name, func(t *testing.T) {
			got, err := modeFromELFMachine(tc.machine, tc.data)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("err = nil, ingin penolakan untuk %s", tc.name)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got != tc.want {
				t.Errorf("mode = %q, ingin %q", got, tc.want)
			}
		})
	}

	peCases := []struct {
		machine uint16
		want    string
		wantErr bool
	}{
		{0x8664, "x86-64", false},
		{0x014c, "x86-32", false},
		{0xaa64, "arm64", false},
		{0x01c4, "", true}, // ARMNT (32-bit ARM), belum didukung
		{0x5064, "", true}, // RISCV64
	}
	for _, tc := range peCases {
		t.Run(fmt.Sprintf("pe/0x%04x", tc.machine), func(t *testing.T) {
			got, err := modeFromPEMachine(tc.machine)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("err = nil, ingin penolakan untuk 0x%04x", tc.machine)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got != tc.want {
				t.Errorf("mode = %q, ingin %q", got, tc.want)
			}
		})
	}
}
