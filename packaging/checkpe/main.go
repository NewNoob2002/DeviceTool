// checkpe 校验 Windows PE 可执行文件的导入表，确保未引入禁止的 DLL 依赖。
// Go 标准库 debug/pe.(*File).ImportedLibraries 目前是空实现（返回 nil），
// 因此直接解析 PE 导入目录（IMAGE_DIRECTORY_ENTRY_IMPORT）提取全部导入 DLL 名称。
package main

import (
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintf(os.Stderr, "用法: %s <pe文件> <禁止的DLL>...\n", os.Args[0])
		os.Exit(2)
	}

	exePath := os.Args[1]
	forbidden := os.Args[2:]

	libs, err := importedDLLs(exePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "解析 PE 导入表失败 %s: %v\n", exePath, err)
		os.Exit(1)
	}
	// Windows Go 程序必然导入系统 DLL（如 KERNEL32.dll）；空列表说明解析异常，不能静默放过。
	if len(libs) == 0 {
		fmt.Fprintf(os.Stderr, "PE 导入表为空，无法确认依赖 (%s)\n", exePath)
		os.Exit(1)
	}

	// Windows DLL 名称不区分大小写，逐项做忽略大小写比对。
	var matched []string
	for _, lib := range libs {
		for _, bad := range forbidden {
			if strings.EqualFold(lib, bad) {
				matched = append(matched, lib)
			}
		}
	}
	if len(matched) > 0 {
		fmt.Fprintf(os.Stderr, "PE 导入表包含禁止的 DLL (%s): %s\n", exePath, strings.Join(matched, ", "))
		os.Exit(1)
	}
}

func importedDLLs(path string) ([]string, error) {
	f, err := pe.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var idd pe.DataDirectory
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		if oh.NumberOfRvaAndSizes <= pe.IMAGE_DIRECTORY_ENTRY_IMPORT {
			return nil, nil
		}
		idd = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_IMPORT]
	case *pe.OptionalHeader32:
		if oh.NumberOfRvaAndSizes <= pe.IMAGE_DIRECTORY_ENTRY_IMPORT {
			return nil, nil
		}
		idd = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_IMPORT]
	default:
		return nil, errors.New("缺少可识别的 PE OptionalHeader")
	}
	if idd.VirtualAddress == 0 {
		return nil, nil
	}

	sec, offset, err := rvaToSection(f, idd.VirtualAddress)
	if err != nil {
		return nil, err
	}
	data, err := sec.Data()
	if err != nil {
		return nil, err
	}
	if offset >= uint32(len(data)) {
		return nil, errors.New("导入表 RVA 超出节数据范围")
	}

	var libs []string
	for cur := data[offset:]; len(cur) >= 20; cur = cur[20:] {
		origFirstThunk := binary.LittleEndian.Uint32(cur[0:4])
		nameRVA := binary.LittleEndian.Uint32(cur[12:16])
		firstThunk := binary.LittleEndian.Uint32(cur[16:20])
		if origFirstThunk == 0 && nameRVA == 0 && firstThunk == 0 {
			break
		}
		if nameRVA == 0 {
			continue
		}
		name, err := readCStringRVA(f, nameRVA)
		if err != nil {
			return nil, err
		}
		libs = append(libs, name)
	}
	return libs, nil
}

func rvaToSection(f *pe.File, rva uint32) (*pe.Section, uint32, error) {
	for _, s := range f.Sections {
		if s.Offset == 0 {
			continue
		}
		size := s.VirtualSize
		if s.Size > size {
			size = s.Size
		}
		if rva >= s.VirtualAddress && rva-s.VirtualAddress < size {
			return s, rva - s.VirtualAddress, nil
		}
	}
	return nil, 0, fmt.Errorf("未找到包含 RVA 0x%x 的节", rva)
}

func readCStringRVA(f *pe.File, rva uint32) (string, error) {
	sec, offset, err := rvaToSection(f, rva)
	if err != nil {
		return "", err
	}
	data, err := sec.Data()
	if err != nil {
		return "", err
	}
	if offset >= uint32(len(data)) {
		return "", fmt.Errorf("字符串 RVA 0x%x 超出节数据范围", rva)
	}
	rest := data[offset:]
	for i, b := range rest {
		if b == 0 {
			return string(rest[:i]), nil
		}
	}
	return "", fmt.Errorf("字符串 RVA 0x%x 缺少结束符", rva)
}
