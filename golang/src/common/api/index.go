/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package api

// This file mirrors src/common/api/index.ts.
// In TypeScript, that file re-exports the public API surface of this module:
// OpenAIRotatingClient/OpenAIClientConfig,
// GeminiRotatingClient/GeminiClientConfig,
// AnthropicRotatingClient/AnthropicClientConfig,
// RotatingApiClient/RotatingApiClientOptions/ApiError, and
// ClientFactory/RotatingClient/ClientOptions.
//
// In Go, exported symbols from files in the same package are already available
// at the package level, so this index file only documents the aggregation
// role and does not redeclare or forward any symbols.
//
// TODO(refactor-go): Keep package-level export ownership in the source files
// above. This index file intentionally does not resolve existing temporary
// placeholder or duplicate-type issues elsewhere in the package.
