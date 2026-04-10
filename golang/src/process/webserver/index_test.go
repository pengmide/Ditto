/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package webserver

import "testing"

func TestInitializeDefaultAdminResetsExistingAdminToFixedPassword(t *testing.T) {
	previousRuntime := currentWebServerRuntime()
	initialAdminPassword = nil
	t.Cleanup(func() {
		RegisterWebServerRuntime(previousRuntime)
		initialAdminPassword = nil
	})

	updatedUserID := ""
	updatedHash := ""

	RegisterWebServerRuntime(WebServerRuntime{
		GetSystemUser: func() (*webServerAuthUser, error) {
			return nil, nil
		},
		FindByUsername: func(username string) *webServerAuthUser {
			if username != DEFAULT_ADMIN_USERNAME {
				return nil
			}

			return &webServerAuthUser{
				ID:           "admin-id",
				Username:     DEFAULT_ADMIN_USERNAME,
				PasswordHash: "old-hash",
			}
		},
		HashPassword: func(password string) string {
			return "hashed:" + password
		},
		UpdatePassword: func(userID string, passwordHash string) error {
			updatedUserID = userID
			updatedHash = passwordHash
			return nil
		},
		SetSystemUserCredentials: func(username string, passwordHash string) error {
			t.Fatalf("SetSystemUserCredentials should not be called, got %q %q", username, passwordHash)
			return nil
		},
		CreateUser: func(username string, passwordHash string) (*webServerAuthUser, error) {
			t.Fatalf("CreateUser should not be called, got %q %q", username, passwordHash)
			return nil, nil
		},
	})

	credentials, err := initializeDefaultAdmin()
	if err != nil {
		t.Fatalf("initializeDefaultAdmin() error = %v", err)
	}
	if credentials == nil {
		t.Fatal("initializeDefaultAdmin() returned nil credentials")
	}
	if credentials.Username != DEFAULT_ADMIN_USERNAME {
		t.Fatalf("credentials.Username = %q, want %q", credentials.Username, DEFAULT_ADMIN_USERNAME)
	}
	if credentials.Password != webServerDefaultAdminPassword {
		t.Fatalf("credentials.Password = %q, want %q", credentials.Password, webServerDefaultAdminPassword)
	}
	if updatedUserID != "admin-id" {
		t.Fatalf("updatedUserID = %q, want admin-id", updatedUserID)
	}
	if updatedHash != "hashed:"+webServerDefaultAdminPassword {
		t.Fatalf("updatedHash = %q, want %q", updatedHash, "hashed:"+webServerDefaultAdminPassword)
	}
	if initialAdminPassword == nil || *initialAdminPassword != webServerDefaultAdminPassword {
		t.Fatalf("initialAdminPassword = %v, want %q", initialAdminPassword, webServerDefaultAdminPassword)
	}
}
