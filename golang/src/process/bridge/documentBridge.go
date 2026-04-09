/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"path/filepath"
	"strings"

	"ditto-golang/src/common/adapter"
	commonTypes "ditto-golang/src/common/types"
)

var _ = adapter.Document

// documentBridgeConversionService mirrors ../services/conversionService.ts.
//
// TODO(refactor-go): Wire the Go mirror of process/services/conversionService
// into this variable once that file exists.
var documentBridgeConversionService commonTypes.ConversionServiceAPI

var (
	documentBridgeWordExtensions = map[string]struct{}{
		".doc":  {},
		".docx": {},
	}
	documentBridgeExcelExtensions = map[string]struct{}{
		".xls":  {},
		".xlsx": {},
	}
	documentBridgePPTExtensions = map[string]struct{}{
		".ppt":  {},
		".pptx": {},
	}
)

// InitDocumentBridge mirrors src/process/bridge/documentBridge.ts.
func InitDocumentBridge() {
	adapter.Document.Convert.Provider(func(request adapter.DocumentConversionRequest) (adapter.DocumentConversionResponse, error) {
		switch request.To {
		case commonTypes.DocumentConversionTargetMarkdown:
			if !documentBridgeEnsureExtension(request.FilePath, documentBridgeWordExtensions) {
				return documentBridgeUnsupportedResult(
					request.To,
					"Only Word documents can be converted to markdown",
				), nil
			}
			if documentBridgeConversionService.WordToMarkdown == nil {
				return documentBridgeUnsupportedResult(
					request.To,
					"TODO(refactor-go): wire process/services/conversionService.wordToMarkdown() before using document.convert",
				), nil
			}

			return commonTypes.MarkdownDocumentConversionResponse{
				To:     request.To,
				Result: documentBridgeConversionService.WordToMarkdown(request.FilePath),
			}, nil

		case commonTypes.DocumentConversionTargetExcelJSON:
			if !documentBridgeEnsureExtension(request.FilePath, documentBridgeExcelExtensions) {
				return documentBridgeUnsupportedResult(
					request.To,
					"Only Excel workbooks can be converted to JSON",
				), nil
			}
			if documentBridgeConversionService.ExcelToJSON == nil {
				return documentBridgeUnsupportedResult(
					request.To,
					"TODO(refactor-go): wire process/services/conversionService.excelToJson() before using document.convert",
				), nil
			}

			return commonTypes.ExcelJSONDocumentConversionResponse{
				To:     request.To,
				Result: documentBridgeConversionService.ExcelToJSON(request.FilePath),
			}, nil

		case commonTypes.DocumentConversionTargetPPTJSON:
			if !documentBridgeEnsureExtension(request.FilePath, documentBridgePPTExtensions) {
				return documentBridgeUnsupportedResult(
					request.To,
					"Only PowerPoint files can be converted to JSON",
				), nil
			}
			if documentBridgeConversionService.PPTToJSON == nil {
				return documentBridgeUnsupportedResult(
					request.To,
					"TODO(refactor-go): wire process/services/conversionService.pptToJson() before using document.convert",
				), nil
			}

			return commonTypes.PPTJSONDocumentConversionResponse{
				To:     request.To,
				Result: documentBridgeConversionService.PPTToJSON(request.FilePath),
			}, nil

		default:
			return documentBridgeUnsupportedResult(
				request.To,
				"Unsupported target format: "+string(request.To),
			), nil
		}
	})
}

func documentBridgeUnsupportedResult(
	to commonTypes.DocumentConversionTarget,
	message string,
) adapter.DocumentConversionResponse {
	errorMessage := message

	switch to {
	case commonTypes.DocumentConversionTargetExcelJSON:
		return commonTypes.ExcelJSONDocumentConversionResponse{
			To: to,
			Result: commonTypes.ConversionResult[commonTypes.ExcelWorkbookData]{
				Success: false,
				Error:   &errorMessage,
			},
		}
	case commonTypes.DocumentConversionTargetPPTJSON:
		return commonTypes.PPTJSONDocumentConversionResponse{
			To: to,
			Result: commonTypes.ConversionResult[commonTypes.PPTJsonData]{
				Success: false,
				Error:   &errorMessage,
			},
		}
	default:
		// The Go type layer only exposes the three known concrete response
		// structs, so unknown targets fall back to the markdown-shaped error.
		return commonTypes.MarkdownDocumentConversionResponse{
			To: to,
			Result: commonTypes.ConversionResult[string]{
				Success: false,
				Error:   &errorMessage,
			},
		}
	}
}

func documentBridgeEnsureExtension(filePath string, allowed map[string]struct{}) bool {
	extension := strings.ToLower(filepath.Ext(filePath))
	_, ok := allowed[extension]
	return ok
}
