//go:build windows && tinyasr && cgo

package asr

import (
	"debug/pe"
	"encoding/binary"
	"fmt"
	"os"
	"testing"
)

// TestWindowsExecutableHasNoTextBaseRelocations guards against linking the
// Windows binary with GNU ld 2.41, which turns Rust's IMAGE_REL_AMD64_SECREL
// TLS offsets into HIGHLOW base relocations. ASLR then corrupts .text TLS
// displacements when the executable loads. The build must use LLVM lld via
// scripts/windows-mingw-cc.
func TestWindowsExecutableHasNoTextBaseRelocations(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("locate test executable: %v", err)
	}
	file, err := pe.Open(executable)
	if err != nil {
		t.Fatalf("open PE executable %s: %v", executable, err)
	}
	defer file.Close()

	optional, ok := file.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		t.Fatalf("%s does not use a PE32+ optional header", executable)
	}
	relocations := optional.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_BASERELOC]
	if relocations.VirtualAddress == 0 || relocations.Size == 0 {
		return
	}
	data, err := readRVA(file, relocations.VirtualAddress, relocations.Size)
	if err != nil {
		t.Fatalf("read PE base relocation directory: %v", err)
	}

	var offending []uint32
	for offset := uint32(0); offset+8 <= uint32(len(data)); {
		pageRVA := binary.LittleEndian.Uint32(data[offset : offset+4])
		blockSize := binary.LittleEndian.Uint32(data[offset+4 : offset+8])
		if blockSize < 8 || offset+blockSize > uint32(len(data)) {
			t.Fatalf("invalid PE base relocation block at offset 0x%x (size %d)", offset, blockSize)
		}
		for entryOffset := offset + 8; entryOffset+2 <= offset+blockSize; entryOffset += 2 {
			entry := binary.LittleEndian.Uint16(data[entryOffset : entryOffset+2])
			relocationType := entry >> 12
			if relocationType != 3 { // IMAGE_REL_BASED_HIGHLOW
				continue
			}
			rva := pageRVA + uint32(entry&0x0fff)
			if sectionIsExecutable(file, rva) {
				offending = append(offending, rva)
			}
		}
		offset += blockSize
	}
	if len(offending) > 0 {
		t.Fatalf("%s contains %d IMAGE_REL_BASED_HIGHLOW base relocations in executable sections (first at RVA 0x%x); link Windows binaries with LLVM lld (see scripts/windows-mingw-cc)", executable, len(offending), offending[0])
	}
}

func readRVA(file *pe.File, rva, size uint32) ([]byte, error) {
	for _, section := range file.Sections {
		span := section.VirtualSize
		if section.Size > span {
			span = section.Size
		}
		if rva < section.VirtualAddress || rva >= section.VirtualAddress+span {
			continue
		}
		start := rva - section.VirtualAddress
		if start+size > section.Size {
			return nil, fmt.Errorf("RVA range 0x%x..0x%x exceeds section %s", rva, rva+size, section.Name)
		}
		data, err := section.Data()
		if err != nil {
			return nil, err
		}
		return data[start : start+size], nil
	}
	return nil, fmt.Errorf("RVA 0x%x is not in any section", rva)
}

func sectionIsExecutable(file *pe.File, rva uint32) bool {
	for _, section := range file.Sections {
		span := section.VirtualSize
		if section.Size > span {
			span = section.Size
		}
		if rva >= section.VirtualAddress && rva < section.VirtualAddress+span {
			return section.Characteristics&pe.IMAGE_SCN_MEM_EXECUTE != 0
		}
	}
	return false
}
