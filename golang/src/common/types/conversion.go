/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package types

// ConversionResult mirrors the shared TS success/data/error wrapper.
type ConversionResult[T any] struct {
	Success bool    `json:"success"`
	Data    *T      `json:"data,omitempty"`
	Error   *string `json:"error,omitempty"`
}

// ExcelSheetImage mirrors embedded image metadata in the Excel JSON shape.
type ExcelSheetImage struct {
	Row    int     `json:"row"`
	Col    int     `json:"col"`
	Src    string  `json:"src"`
	Width  *int    `json:"width,omitempty"`
	Height *int    `json:"height,omitempty"`
	Alt    *string `json:"alt,omitempty"`
}

// ExcelCellRef mirrors the XLSX-style row/column coordinate pair.
type ExcelCellRef struct {
	Row int `json:"r"`
	Col int `json:"c"`
}

// ExcelMergeRange mirrors the inline merge range object from the TS type.
type ExcelMergeRange struct {
	Start ExcelCellRef `json:"s"`
	End   ExcelCellRef `json:"e"`
}

// ExcelSheetData mirrors the sheet-level Excel intermediate format.
type ExcelSheetData struct {
	Name   string            `json:"name"`
	Data   [][]any           `json:"data"`
	Merges []ExcelMergeRange `json:"merges,omitempty"`
	Images []ExcelSheetImage `json:"images,omitempty"`
}

// ExcelWorkbookData mirrors the workbook-level Excel intermediate format.
type ExcelWorkbookData struct {
	Sheets []ExcelSheetData `json:"sheets"`
}

// PPTSlideData mirrors a single PPT slide entry in the intermediate JSON format.
type PPTSlideData struct {
	SlideNumber int `json:"slideNumber"`
	Content     any `json:"content"`
}

// PPTJsonData mirrors the PowerPoint JSON payload.
type PPTJsonData struct {
	Slides []PPTSlideData `json:"slides"`
	Raw    any            `json:"raw,omitempty"`
}

// ConversionServiceAPI mirrors the TS object-shaped service contract.
// Promise payloads are represented by synchronous result values at the type layer.
type ConversionServiceAPI struct {
	WordToMarkdown func(filePath string) ConversionResult[string]
	MarkdownToWord func(markdown string, targetPath string) ConversionResult[struct{}]
	ExcelToJSON    func(filePath string) ConversionResult[ExcelWorkbookData]
	JSONToExcel    func(data ExcelWorkbookData, targetPath string) ConversionResult[struct{}]
	PPTToJSON      func(filePath string) ConversionResult[PPTJsonData]
	MarkdownToPDF  func(markdown string, targetPath string) ConversionResult[struct{}]
	HTMLToPDF      func(html string, targetPath string) ConversionResult[struct{}]
}

// DocumentConversionTarget mirrors the TS string literal union.
type DocumentConversionTarget string

const (
	DocumentConversionTargetMarkdown  DocumentConversionTarget = "markdown"
	DocumentConversionTargetExcelJSON DocumentConversionTarget = "excel-json"
	DocumentConversionTargetPPTJSON   DocumentConversionTarget = "ppt-json"
)

// DocumentConversionRequest mirrors the unified conversion request payload.
type DocumentConversionRequest struct {
	FilePath string                   `json:"filePath"`
	To       DocumentConversionTarget `json:"to"`
}

// DocumentConversionResponse mirrors the TS discriminated union at the type layer.
// TODO(refactor-go): Add target-aware runtime decoding if these responses start
// being unmarshaled from raw JSON in Go.
type DocumentConversionResponse interface {
	isDocumentConversionResponse()
}

type MarkdownDocumentConversionResponse struct {
	To     DocumentConversionTarget `json:"to"`
	Result ConversionResult[string] `json:"result"`
}

type ExcelJSONDocumentConversionResponse struct {
	To     DocumentConversionTarget            `json:"to"`
	Result ConversionResult[ExcelWorkbookData] `json:"result"`
}

type PPTJSONDocumentConversionResponse struct {
	To     DocumentConversionTarget      `json:"to"`
	Result ConversionResult[PPTJsonData] `json:"result"`
}

func (MarkdownDocumentConversionResponse) isDocumentConversionResponse()  {}
func (ExcelJSONDocumentConversionResponse) isDocumentConversionResponse() {}
func (PPTJSONDocumentConversionResponse) isDocumentConversionResponse()   {}
