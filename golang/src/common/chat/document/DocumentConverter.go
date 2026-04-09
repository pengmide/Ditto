/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package document

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const documentConverterTODOMessage = "TODO(refactor-go): wire document conversion runtime for src/common/chat/document/DocumentConverter.ts"

var markdownTableSeparatorCellPattern = regexp.MustCompile(`^-+$`)

/**
 * 文档转换器 - Markdown 中心化
 *
 * 核心理念：所有可编辑文档都转换为 Markdown 进行统一编辑
 * Word/Excel → Markdown → 编辑 → Word/Excel/PDF
 */
type DocumentConverter struct{}

type documentConverterSheet struct {
	Name string
	Data [][]any
}

type documentConverterRuntime interface {
	WordToMarkdown(arrayBuffer []byte) (string, error)
	MarkdownToWord(markdown string) ([]byte, error)
	ReadExcelSheets(arrayBuffer []byte) ([]documentConverterSheet, error)
	WriteExcelSheets(sheets []documentConverterSheet) ([]byte, error)
}

// TODO(refactor-go): Wire this runtime from the concrete Go mirror of the
// document conversion libraries used by src/common/chat/document/DocumentConverter.ts.
// This file intentionally preserves direct conversion runtime calls and does not
// provide a local fallback implementation.
var documentConverterRuntimeImpl documentConverterRuntime

var DocumentConverterShared = &DocumentConverter{}

/**
 * Word → Markdown
 * 使用 mammoth + turndown
 */
func (converter *DocumentConverter) WordToMarkdown(arrayBuffer []byte) (string, error) {
	runtime, err := documentConverterRuntimeOrError()
	if err != nil {
		return "", err
	}

	return runtime.WordToMarkdown(arrayBuffer)
}

/**
 * Markdown → Word
 * 使用 docx 库将 Markdown 转换为 Word 文档
 */
func (converter *DocumentConverter) MarkdownToWord(markdown string) ([]byte, error) {
	runtime, err := documentConverterRuntimeOrError()
	if err != nil {
		return nil, err
	}

	return runtime.MarkdownToWord(markdown)
}

/**
 * Excel → Markdown (表格)
 * 使用 SheetJS
 */
func (converter *DocumentConverter) ExcelToMarkdown(arrayBuffer []byte) (string, error) {
	runtime, err := documentConverterRuntimeOrError()
	if err != nil {
		return "", err
	}

	sheets, err := runtime.ReadExcelSheets(arrayBuffer)
	if err != nil {
		return "", err
	}

	var builder strings.Builder

	for _, sheet := range sheets {
		if len(sheets) > 1 {
			builder.WriteString("## ")
			builder.WriteString(sheet.Name)
			builder.WriteString("\n\n")
		}

		if len(sheet.Data) == 0 {
			continue
		}

		headers := make([]string, 0, len(sheet.Data[0]))
		for _, cell := range sheet.Data[0] {
			headers = append(headers, stringifyMarkdownCell(cell))
		}

		builder.WriteString("| ")
		builder.WriteString(strings.Join(headers, " | "))
		builder.WriteString(" |\n")

		separator := make([]string, len(headers))
		for index := range separator {
			separator[index] = "---"
		}

		builder.WriteString("| ")
		builder.WriteString(strings.Join(separator, " | "))
		builder.WriteString(" |\n")

		for rowIndex := 1; rowIndex < len(sheet.Data); rowIndex++ {
			row := make([]string, 0, len(sheet.Data[rowIndex]))
			for _, cell := range sheet.Data[rowIndex] {
				row = append(row, stringifyMarkdownCell(cell))
			}

			for len(row) < len(headers) {
				row = append(row, "")
			}

			builder.WriteString("| ")
			builder.WriteString(strings.Join(row, " | "))
			builder.WriteString(" |\n")
		}

		builder.WriteString("\n")
	}

	return builder.String(), nil
}

/**
 * Markdown → Excel
 * 解析 Markdown 表格并转换为 Excel
 */
func (converter *DocumentConverter) MarkdownToExcel(markdown string) ([]byte, error) {
	runtime, err := documentConverterRuntimeOrError()
	if err != nil {
		return nil, err
	}

	sheets := converter.parseMarkdownTables(markdown)
	return runtime.WriteExcelSheets(sheets)
}

/**
 * 解析 Markdown 表格
 */
func (converter *DocumentConverter) parseMarkdownTables(markdown string) []documentConverterSheet {
	sheets := make([]documentConverterSheet, 0)
	lines := strings.Split(markdown, "\n")

	var currentSheet *documentConverterSheet
	currentTable := make([][]any, 0)

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)

		if strings.HasPrefix(line, "## ") {
			if currentSheet != nil && len(currentTable) > 0 {
				currentSheet.Data = currentTable
				sheets = append(sheets, *currentSheet)
			}

			currentSheet = &documentConverterSheet{
				Name: strings.TrimSpace(line[3:]),
				Data: [][]any{},
			}
			currentTable = make([][]any, 0)
			continue
		}

		if strings.HasPrefix(line, "|") {
			rawCells := strings.Split(line, "|")
			cells := make([]any, 0, max(len(rawCells)-2, 0))

			for index, cell := range rawCells {
				if index == 0 || index == len(rawCells)-1 {
					continue
				}

				cells = append(cells, strings.TrimSpace(cell))
			}

			if everyMarkdownSeparatorCell(cells) {
				continue
			}

			currentTable = append(currentTable, cells)
		} else if len(currentTable) > 0 {
			if currentSheet != nil {
				currentSheet.Data = currentTable
				sheets = append(sheets, *currentSheet)
				currentSheet = nil
			} else {
				sheets = append(sheets, documentConverterSheet{
					Name: fmt.Sprintf("Sheet%d", len(sheets)+1),
					Data: currentTable,
				})
			}

			currentTable = make([][]any, 0)
		}
	}

	if len(currentTable) > 0 {
		if currentSheet != nil {
			currentSheet.Data = currentTable
			sheets = append(sheets, *currentSheet)
		} else {
			sheets = append(sheets, documentConverterSheet{
				Name: fmt.Sprintf("Sheet%d", len(sheets)+1),
				Data: currentTable,
			})
		}
	}

	return sheets
}

func documentConverterRuntimeOrError() (documentConverterRuntime, error) {
	if documentConverterRuntimeImpl == nil {
		return nil, fmt.Errorf(documentConverterTODOMessage)
	}

	return documentConverterRuntimeImpl, nil
}

func everyMarkdownSeparatorCell(cells []any) bool {
	if len(cells) == 0 {
		return false
	}

	for _, cell := range cells {
		cellString, ok := cell.(string)
		if !ok || !markdownTableSeparatorCellPattern.MatchString(cellString) {
			return false
		}
	}

	return true
}

func stringifyMarkdownCell(cell any) string {
	if cell == nil {
		return ""
	}

	switch value := cell.(type) {
	case string:
		return value
	case bool:
		if !value {
			return ""
		}
		return strconv.FormatBool(value)
	case int:
		if value == 0 {
			return ""
		}
		return strconv.Itoa(value)
	case int8:
		if value == 0 {
			return ""
		}
		return strconv.FormatInt(int64(value), 10)
	case int16:
		if value == 0 {
			return ""
		}
		return strconv.FormatInt(int64(value), 10)
	case int32:
		if value == 0 {
			return ""
		}
		return strconv.FormatInt(int64(value), 10)
	case int64:
		if value == 0 {
			return ""
		}
		return strconv.FormatInt(value, 10)
	case uint:
		if value == 0 {
			return ""
		}
		return strconv.FormatUint(uint64(value), 10)
	case uint8:
		if value == 0 {
			return ""
		}
		return strconv.FormatUint(uint64(value), 10)
	case uint16:
		if value == 0 {
			return ""
		}
		return strconv.FormatUint(uint64(value), 10)
	case uint32:
		if value == 0 {
			return ""
		}
		return strconv.FormatUint(uint64(value), 10)
	case uint64:
		if value == 0 {
			return ""
		}
		return strconv.FormatUint(value, 10)
	case float32:
		if value == 0 {
			return ""
		}
		return strconv.FormatFloat(float64(value), 'f', -1, 32)
	case float64:
		if value == 0 {
			return ""
		}
		return strconv.FormatFloat(value, 'f', -1, 64)
	default:
		return fmt.Sprint(cell)
	}
}

func max(a int, b int) int {
	if a > b {
		return a
	}

	return b
}
