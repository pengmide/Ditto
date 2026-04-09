/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"context"
	"fmt"
	"os"
	"strings"

	"ditto-golang/src/common/adapter"
)

const bedrockBridgeDefaultModel = "anthropic.claude-sonnet-4-5-20250929-v1:0"

const (
	bedrockBridgeEnvAccessKeyID     = "AWS_ACCESS_KEY_ID"
	bedrockBridgeEnvSecretAccessKey = "AWS_SECRET_ACCESS_KEY"
	bedrockBridgeEnvProfile         = "AWS_PROFILE"
	bedrockBridgeEnvRegion          = "AWS_REGION"
)

var _ = adapter.Bedrock

var (
	// Temporary injection point for the Go mirror of:
	// @office-ai/aioncli-core/dist/src/core/bedrockContentGenerator.js
	//
	// Keep this lazy so the bridge does not force-load the external Bedrock
	// dependency until bedrock.test-connection is actually invoked.
	bedrockBridgeNewContentGenerator func(
		options bedrockBridgeContentGeneratorOptions,
	) (bedrockBridgeContentGenerator, error)
)

type bedrockBridgeConfig struct {
	AuthMethod      string  `json:"authMethod"`
	Region          string  `json:"region"`
	AccessKeyID     *string `json:"accessKeyId,omitempty"`
	SecretAccessKey *string `json:"secretAccessKey,omitempty"`
	Profile         *string `json:"profile,omitempty"`
}

type bedrockBridgeTestConnectionRequest struct {
	BedrockConfig bedrockBridgeConfig `json:"bedrockConfig"`
}

type bedrockBridgeTestConnectionData struct {
	Msg *string `json:"msg,omitempty"`
}

type bedrockBridgeTestConnectionResponse struct {
	Success bool                             `json:"success"`
	Data    *bedrockBridgeTestConnectionData `json:"data,omitempty"`
	Msg     *string                          `json:"msg,omitempty"`
}

type bedrockBridgeContentGeneratorOptions struct {
	Model  string
	Region string
}

type bedrockBridgeCountTokensRequest struct {
	Model    string
	Contents string
}

type bedrockBridgeContentGenerator interface {
	CountTokens(ctx context.Context, request bedrockBridgeCountTokensRequest) error
}

type bedrockBridgeEnvValue struct {
	Value   string
	Present bool
}

type bedrockBridgeEnvSnapshot struct {
	AccessKeyID     bedrockBridgeEnvValue
	SecretAccessKey bedrockBridgeEnvValue
	Profile         bedrockBridgeEnvValue
	Region          bedrockBridgeEnvValue
}

// InitBedrockBridge mirrors src/process/bridge/bedrockBridge.ts.
func InitBedrockBridge() {
	fsBridgeRegisterMirrorProvider[bedrockBridgeTestConnectionRequest, bedrockBridgeTestConnectionResponse](
		adapter.Bedrock.TestConnection,
		func(request bedrockBridgeTestConnectionRequest) (response bedrockBridgeTestConnectionResponse, err error) {
			defer func() {
				if recovered := recover(); recovered != nil {
					message := "Connection failed: " + bedrockBridgeRecoveredMessage(recovered)
					response = bedrockBridgeTestConnectionResponse{
						Success: false,
						Msg:     bedrockBridgeStringPointer(message),
					}
					err = nil
				}
			}()

			if err := bedrockBridgeTestConnection(request.BedrockConfig); err != nil {
				message := "Connection failed: " + err.Error()
				return bedrockBridgeTestConnectionResponse{
					Success: false,
					Msg:     bedrockBridgeStringPointer(message),
				}, nil
			}

			message := "Connection successful! AWS credentials are valid."
			return bedrockBridgeTestConnectionResponse{
				Success: true,
				Msg:     bedrockBridgeStringPointer(message),
			}, nil
		},
	)
}

func bedrockBridgeTestConnection(config bedrockBridgeConfig) error {
	contentGeneratorFactory, err := bedrockBridgeGetContentGeneratorFactory()
	if err != nil {
		return err
	}

	originalEnv := bedrockBridgeCaptureEnv()
	defer bedrockBridgeRestoreEnv(originalEnv)

	if err := bedrockBridgeApplyConfigEnv(config); err != nil {
		return err
	}

	client, err := contentGeneratorFactory(bedrockBridgeContentGeneratorOptions{
		Model:  bedrockBridgeDefaultModel,
		Region: config.Region,
	})
	if err != nil {
		return err
	}
	if client == nil {
		return bedrockBridgeTodo(
			"BedrockContentGenerator constructor returned nil for bedrock.test-connection",
		)
	}

	return client.CountTokens(context.Background(), bedrockBridgeCountTokensRequest{
		Model:    bedrockBridgeDefaultModel,
		Contents: "test",
	})
}

func bedrockBridgeGetContentGeneratorFactory() (
	func(options bedrockBridgeContentGeneratorOptions) (bedrockBridgeContentGenerator, error),
	error,
) {
	if bedrockBridgeNewContentGenerator == nil {
		return nil, bedrockBridgeTodo(
			"wire BedrockContentGenerator before using bedrock.test-connection",
		)
	}

	return bedrockBridgeNewContentGenerator, nil
}

func bedrockBridgeApplyConfigEnv(config bedrockBridgeConfig) error {
	switch config.AuthMethod {
	case "accessKey":
		if bedrockBridgeStringValue(config.AccessKeyID) == "" ||
			bedrockBridgeStringValue(config.SecretAccessKey) == "" {
			return fmt.Errorf("AWS credentials missing for access key authentication")
		}

		if err := os.Setenv(bedrockBridgeEnvAccessKeyID, *config.AccessKeyID); err != nil {
			return err
		}
		if err := os.Setenv(bedrockBridgeEnvSecretAccessKey, *config.SecretAccessKey); err != nil {
			return err
		}
		if err := os.Unsetenv(bedrockBridgeEnvProfile); err != nil {
			return err
		}

	case "profile":
		if bedrockBridgeStringValue(config.Profile) == "" {
			return fmt.Errorf("AWS profile name missing")
		}

		if err := os.Setenv(bedrockBridgeEnvProfile, *config.Profile); err != nil {
			return err
		}
		if err := os.Unsetenv(bedrockBridgeEnvAccessKeyID); err != nil {
			return err
		}
		if err := os.Unsetenv(bedrockBridgeEnvSecretAccessKey); err != nil {
			return err
		}
	}

	return os.Setenv(bedrockBridgeEnvRegion, config.Region)
}

func bedrockBridgeCaptureEnv() bedrockBridgeEnvSnapshot {
	return bedrockBridgeEnvSnapshot{
		AccessKeyID:     bedrockBridgeLookupEnv(bedrockBridgeEnvAccessKeyID),
		SecretAccessKey: bedrockBridgeLookupEnv(bedrockBridgeEnvSecretAccessKey),
		Profile:         bedrockBridgeLookupEnv(bedrockBridgeEnvProfile),
		Region:          bedrockBridgeLookupEnv(bedrockBridgeEnvRegion),
	}
}

func bedrockBridgeRestoreEnv(snapshot bedrockBridgeEnvSnapshot) {
	bedrockBridgeRestoreEnvValue(bedrockBridgeEnvAccessKeyID, snapshot.AccessKeyID)
	bedrockBridgeRestoreEnvValue(bedrockBridgeEnvSecretAccessKey, snapshot.SecretAccessKey)
	bedrockBridgeRestoreEnvValue(bedrockBridgeEnvProfile, snapshot.Profile)
	bedrockBridgeRestoreEnvValue(bedrockBridgeEnvRegion, snapshot.Region)
}

func bedrockBridgeLookupEnv(name string) bedrockBridgeEnvValue {
	value, present := os.LookupEnv(name)
	return bedrockBridgeEnvValue{
		Value:   value,
		Present: present,
	}
}

func bedrockBridgeRestoreEnvValue(name string, value bedrockBridgeEnvValue) {
	if value.Present {
		_ = os.Setenv(name, value.Value)
		return
	}

	_ = os.Unsetenv(name)
}

func bedrockBridgeStringPointer(value string) *string {
	return &value
}

func bedrockBridgeStringValue(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func bedrockBridgeRecoveredMessage(recovered any) string {
	switch value := recovered.(type) {
	case nil:
		return "unknown error"
	case error:
		return value.Error()
	case string:
		if strings.TrimSpace(value) == "" {
			return "unknown error"
		}
		return value
	default:
		return fmt.Sprint(value)
	}
}

func bedrockBridgeTodo(format string, args ...any) error {
	return fmt.Errorf("TODO(refactor-go): "+format, args...)
}
