/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package service

import (
	"bytes"
	"crypto/hmac"
	crand "crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"math/big"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	authrepository "ditto-golang/src/process/webserver/auth/repository"
	webconfig "ditto-golang/src/process/webserver/config"
	"golang.org/x/crypto/bcrypt"
)

const (
	authServiceSaltRounds               = 12
	authServiceTokenIssuer              = "aionui"
	authServiceTokenAudience            = "aionui-webui"
	authServiceBlacklistCleanupInterval = time.Hour
	authServiceMinimumVerifyDelay       = 50 * time.Millisecond
	authServiceDummyBcryptPassword      = "aionui-auth-dummy-password"
	authServiceDummyBcryptHash          = "$2a$12$s5cKddFA1hp06nhAubmZa.eT3/xT9Bmve36cul7fZ6ch2mz9EITDu"
)

var (
	authServiceUsernamePattern     = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	authServiceUsernameEdgePattern = regexp.MustCompile(`^[_-]|[_-]$`)
	authServiceWeakPasswords       = map[string]struct{}{
		"password":  {},
		"12345678":  {},
		"123456789": {},
		"qwertyui":  {},
		"abcdefgh":  {},
	}

	authServiceJWTSecretMu sync.RWMutex
	authServiceJWTSecret   string

	authServiceBlacklistMu    sync.RWMutex
	authServiceTokenBlacklist = map[string]int64{}
	authServiceCleanupOnce    sync.Once
)

// TokenPayload mirrors src/process/webserver/auth/service/AuthService.ts.
type TokenPayload struct {
	UserID   string `json:"userId"`
	Username string `json:"username"`
	Iat      *int64 `json:"iat,omitempty"`
	Exp      *int64 `json:"exp,omitempty"`
}

type rawTokenPayload struct {
	UserID   any    `json:"userId"`
	Username string `json:"username"`
	Issuer   string `json:"iss,omitempty"`
	Audience any    `json:"aud,omitempty"`
	Iat      *int64 `json:"iat,omitempty"`
	Exp      *int64 `json:"exp,omitempty"`
	Nbf      *int64 `json:"nbf,omitempty"`
}

type jwtHeader struct {
	Alg  string `json:"alg"`
	Type string `json:"typ"`
}

// UserCredentials mirrors the bootstrap credentials object created by TS.
type UserCredentials struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	CreatedAt int64  `json:"createdAt"`
}

// ValidationResult mirrors the TS validation return shape.
type ValidationResult struct {
	IsValid bool     `json:"isValid"`
	Errors  []string `json:"errors"`
}

type tokenValidationErrorKind string

const (
	tokenValidationErrorMalformed        tokenValidationErrorKind = "malformed"
	tokenValidationErrorInvalidPayload   tokenValidationErrorKind = "invalid-payload"
	tokenValidationErrorInvalidAlgorithm tokenValidationErrorKind = "invalid-algorithm"
	tokenValidationErrorInvalidSignature tokenValidationErrorKind = "invalid-signature"
	tokenValidationErrorInvalidIssuer    tokenValidationErrorKind = "invalid-issuer"
	tokenValidationErrorInvalidAudience  tokenValidationErrorKind = "invalid-audience"
	tokenValidationErrorExpired          tokenValidationErrorKind = "expired"
	tokenValidationErrorNotBefore        tokenValidationErrorKind = "not-before"
)

type tokenValidationError struct {
	kind    tokenValidationErrorKind
	message string
	cause   error
}

func (errorValue *tokenValidationError) Error() string {
	if errorValue == nil {
		return ""
	}

	if errorValue.cause == nil {
		return errorValue.message
	}

	return errorValue.message + ": " + errorValue.cause.Error()
}

func (errorValue *tokenValidationError) Unwrap() error {
	if errorValue == nil {
		return nil
	}

	return errorValue.cause
}

type authServiceNamespace struct{}

// AuthService mirrors the exported TS class via a zero-value namespace.
var AuthService = authServiceNamespace{}

// BlacklistToken mirrors AuthService.blacklistToken().
func BlacklistToken(token string) {
	AuthService.BlacklistToken(token)
}

// BlacklistToken mirrors AuthService.blacklistToken().
func (authServiceNamespace) BlacklistToken(token string) {
	tokenHash := authServiceHashToken(token)
	expiry := authServiceDefaultBlacklistExpiry()

	if decoded := authServiceDecodeTokenPayload(token); decoded != nil && decoded.Exp != nil {
		expiry = *decoded.Exp * 1000
	}

	authServiceBlacklistMu.Lock()
	authServiceTokenBlacklist[tokenHash] = expiry
	authServiceBlacklistMu.Unlock()

	authServiceStartBlacklistCleanup()
}

// IsTokenBlacklisted mirrors AuthService.isTokenBlacklisted().
func IsTokenBlacklisted(token string) bool {
	return AuthService.IsTokenBlacklisted(token)
}

// IsTokenBlacklisted mirrors AuthService.isTokenBlacklisted().
func (authServiceNamespace) IsTokenBlacklisted(token string) bool {
	tokenHash := authServiceHashToken(token)

	authServiceBlacklistMu.RLock()
	expiry, exists := authServiceTokenBlacklist[tokenHash]
	authServiceBlacklistMu.RUnlock()

	if !exists {
		return false
	}

	if time.Now().UnixMilli() > expiry {
		authServiceBlacklistMu.Lock()
		delete(authServiceTokenBlacklist, tokenHash)
		authServiceBlacklistMu.Unlock()
		return false
	}

	return true
}

// GetJWTSecret mirrors AuthService.getJwtSecret().
func GetJWTSecret() string {
	return AuthService.GetJWTSecret()
}

// GetJWTSecret mirrors AuthService.getJwtSecret().
func (authServiceNamespace) GetJWTSecret() string {
	if cachedSecret, ok := authServiceCachedJWTSecret(); ok {
		return cachedSecret
	}

	if environmentSecret := os.Getenv("JWT_SECRET"); environmentSecret != "" {
		authServiceSetJWTSecret(environmentSecret)
		return environmentSecret
	}

	systemUser, err := authrepository.UserRepository.GetSystemUser()
	if err != nil {
		log.Printf("Failed to get/save JWT secret: %v", err)
		temporarySecret := authServiceGenerateSecretKey()
		authServiceSetJWTSecret(temporarySecret)
		return temporarySecret
	}

	if systemUser != nil && systemUser.JWTSecret != nil && *systemUser.JWTSecret != "" {
		authServiceSetJWTSecret(*systemUser.JWTSecret)
		return *systemUser.JWTSecret
	}

	if systemUser != nil {
		newSecret := authServiceGenerateSecretKey()
		if updateErr := authrepository.UserRepository.UpdateJWTSecret(systemUser.ID, newSecret); updateErr != nil {
			log.Printf("Failed to get/save JWT secret: %v", updateErr)
			temporarySecret := authServiceGenerateSecretKey()
			authServiceSetJWTSecret(temporarySecret)
			return temporarySecret
		}

		authServiceSetJWTSecret(newSecret)
		return newSecret
	}

	log.Printf("[AuthService] System WebUI user not found, using temporary secret")
	temporarySecret := authServiceGenerateSecretKey()
	authServiceSetJWTSecret(temporarySecret)
	return temporarySecret
}

// InvalidateAllTokens mirrors AuthService.invalidateAllTokens().
func InvalidateAllTokens() {
	AuthService.InvalidateAllTokens()
}

// InvalidateAllTokens mirrors AuthService.invalidateAllTokens().
func (authServiceNamespace) InvalidateAllTokens() {
	systemUser, err := authrepository.UserRepository.GetSystemUser()
	if err != nil {
		log.Printf("Failed to invalidate tokens: %v", err)
		return
	}

	if systemUser == nil {
		log.Printf("[AuthService] System WebUI user not found, cannot invalidate tokens")
		return
	}

	newSecret := authServiceGenerateSecretKey()
	if updateErr := authrepository.UserRepository.UpdateJWTSecret(systemUser.ID, newSecret); updateErr != nil {
		log.Printf("Failed to invalidate tokens: %v", updateErr)
		return
	}

	authServiceSetJWTSecret(newSecret)
}

// HashPassword mirrors AuthService.hashPassword().
func HashPassword(password string) string {
	return AuthService.HashPassword(password)
}

// HashPassword mirrors AuthService.hashPassword().
func (authServiceNamespace) HashPassword(password string) string {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), authServiceSaltRounds)
	if err != nil {
		panic(fmt.Errorf("AuthService.HashPassword: %w", err))
	}

	return string(hash)
}

// VerifyPassword mirrors AuthService.verifyPassword().
func VerifyPassword(password string, hash string) bool {
	return AuthService.VerifyPassword(password, hash)
}

// VerifyPassword mirrors AuthService.verifyPassword().
func (authServiceNamespace) VerifyPassword(password string, hash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// GenerateToken mirrors AuthService.generateToken().
func GenerateToken(user *authrepository.AuthUser) string {
	return AuthService.GenerateToken(user)
}

// GenerateToken mirrors AuthService.generateToken().
func (authServiceNamespace) GenerateToken(user *authrepository.AuthUser) string {
	if user == nil {
		panic("AuthService.GenerateToken: user is nil")
	}

	issuedAt := time.Now().Unix()
	expiresAt := issuedAt + int64(authServiceTokenExpiryDuration()/time.Second)

	payload := rawTokenPayload{
		UserID:   user.ID,
		Username: user.Username,
		Issuer:   authServiceTokenIssuer,
		Audience: authServiceTokenAudience,
		Iat:      &issuedAt,
		Exp:      &expiresAt,
	}

	return authServiceSignToken(payload, GetJWTSecret())
}

// VerifyToken mirrors AuthService.verifyToken().
func VerifyToken(token string) *TokenPayload {
	return AuthService.VerifyToken(token)
}

// VerifyToken mirrors AuthService.verifyToken().
func (authServiceNamespace) VerifyToken(token string) *TokenPayload {
	if IsTokenBlacklisted(token) {
		return nil
	}

	decoded, err := authServiceVerifySignedToken(token)
	if err == nil {
		return decoded
	}

	if authServiceIsTokenValidationError(err) {
		return nil
	}

	log.Printf("Token verification failed: %v", err)
	return nil
}

// VerifyWebSocketToken mirrors AuthService.verifyWebSocketToken().
func VerifyWebSocketToken(token string) *TokenPayload {
	return AuthService.VerifyWebSocketToken(token)
}

// VerifyWebSocketToken mirrors AuthService.verifyWebSocketToken().
func (authServiceNamespace) VerifyWebSocketToken(token string) *TokenPayload {
	if IsTokenBlacklisted(token) {
		return nil
	}

	decoded, err := authServiceVerifySignedToken(token)
	if err == nil {
		return decoded
	}

	if authServiceIsTokenExpiredError(err) {
		return nil
	}

	log.Printf("WebSocket token verification failed: %v", err)
	return nil
}

// RefreshToken mirrors AuthService.refreshToken().
func RefreshToken(token string) *string {
	return AuthService.RefreshToken(token)
}

// RefreshToken mirrors AuthService.refreshToken().
func (authServiceNamespace) RefreshToken(token string) *string {
	decoded := VerifyToken(token)
	if decoded == nil {
		return nil
	}

	refreshed := GenerateToken(&authrepository.AuthUser{
		ID:       authServiceNormalizeUserID(decoded.UserID),
		Username: decoded.Username,
	})

	return &refreshed
}

// GenerateRandomPassword mirrors AuthService.generateRandomPassword().
func GenerateRandomPassword() string {
	return AuthService.GenerateRandomPassword()
}

// GenerateRandomPassword mirrors AuthService.generateRandomPassword().
func (authServiceNamespace) GenerateRandomPassword() string {
	passwordLength := 12 + authServiceRandomInt(5)

	const lowercase = "abcdefghijklmnopqrstuvwxyz"
	const uppercase = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	const digits = "0123456789"
	const special = "!@#$%^&*"
	const allChars = lowercase + uppercase + digits + special

	passwordChars := []byte{
		authServiceRandomChar(lowercase),
		authServiceRandomChar(uppercase),
		authServiceRandomChar(digits),
		authServiceRandomChar(special),
	}

	remainingLength := passwordLength - len(passwordChars)
	if remainingLength < 0 {
		remainingLength = 0
	}

	for index := 0; index < remainingLength; index++ {
		passwordChars = append(passwordChars, authServiceRandomChar(allChars))
	}

	for index := len(passwordChars) - 1; index > 0; index-- {
		swapIndex := authServiceRandomInt(index + 1)
		passwordChars[index], passwordChars[swapIndex] = passwordChars[swapIndex], passwordChars[index]
	}

	return string(passwordChars)
}

// GenerateUserCredentials mirrors AuthService.generateUserCredentials().
func GenerateUserCredentials() UserCredentials {
	return AuthService.GenerateUserCredentials()
}

// GenerateUserCredentials mirrors AuthService.generateUserCredentials().
func (authServiceNamespace) GenerateUserCredentials() UserCredentials {
	usernameLength := authServiceRandomIntRange(6, 9)
	const usernameChars = "abcdefghijklmnopqrstuvwxyz0123456789"

	var builder strings.Builder
	builder.Grow(usernameLength)
	for index := 0; index < usernameLength; index++ {
		builder.WriteByte(authServiceRandomChar(usernameChars))
	}

	return UserCredentials{
		Username:  builder.String(),
		Password:  GenerateRandomPassword(),
		CreatedAt: time.Now().UnixMilli(),
	}
}

// ValidatePasswordStrength mirrors AuthService.validatePasswordStrength().
func ValidatePasswordStrength(password string) ValidationResult {
	return AuthService.ValidatePasswordStrength(password)
}

// ValidatePasswordStrength mirrors AuthService.validatePasswordStrength().
func (authServiceNamespace) ValidatePasswordStrength(password string) ValidationResult {
	errorsList := make([]string, 0, 3)

	if len(password) < 8 {
		errorsList = append(errorsList, "PASSWORD_TOO_SHORT")
	}

	if len(password) > 128 {
		errorsList = append(errorsList, "PASSWORD_TOO_LONG")
	}

	if _, isWeak := authServiceWeakPasswords[strings.ToLower(password)]; isWeak {
		errorsList = append(errorsList, "PASSWORD_TOO_COMMON")
	}

	return ValidationResult{
		IsValid: len(errorsList) == 0,
		Errors:  errorsList,
	}
}

// ValidateUsername mirrors AuthService.validateUsername().
func ValidateUsername(username string) ValidationResult {
	return AuthService.ValidateUsername(username)
}

// ValidateUsername mirrors AuthService.validateUsername().
func (authServiceNamespace) ValidateUsername(username string) ValidationResult {
	errorsList := make([]string, 0, 4)

	if len(username) < 3 {
		errorsList = append(errorsList, "Username must be at least 3 characters long")
	}

	if len(username) > 32 {
		errorsList = append(errorsList, "Username must be less than 32 characters long")
	}

	if !authServiceUsernamePattern.MatchString(username) {
		errorsList = append(errorsList, "Username can only contain letters, numbers, hyphens, and underscores")
	}

	if authServiceUsernameEdgePattern.MatchString(username) {
		errorsList = append(errorsList, "Username cannot start or end with hyphen or underscore")
	}

	return ValidationResult{
		IsValid: len(errorsList) == 0,
		Errors:  errorsList,
	}
}

// GenerateSessionID mirrors AuthService.generateSessionId().
func GenerateSessionID() string {
	return AuthService.GenerateSessionID()
}

// GenerateSessionID mirrors AuthService.generateSessionId().
func (authServiceNamespace) GenerateSessionID() string {
	return authServiceRandomHex(32)
}

// ConstantTimeVerify mirrors AuthService.constantTimeVerify().
func ConstantTimeVerify(provided string, expected string, hashProvided bool) bool {
	return AuthService.ConstantTimeVerify(provided, expected, hashProvided)
}

// ConstantTimeVerify mirrors AuthService.constantTimeVerify().
func (authServiceNamespace) ConstantTimeVerify(provided string, expected string, hashProvided bool) bool {
	startedAt := time.Now()

	var result bool
	if hashProvided {
		result = VerifyPassword(provided, expected)
	} else {
		result = authServiceTimingSafeCompare(provided, expected)
	}

	if elapsed := time.Since(startedAt); elapsed < authServiceMinimumVerifyDelay {
		time.Sleep(authServiceMinimumVerifyDelay - elapsed)
	}

	return result
}

// ConstantTimeVerifyMissingUser mirrors AuthService.constantTimeVerifyMissingUser().
func ConstantTimeVerifyMissingUser() bool {
	return AuthService.ConstantTimeVerifyMissingUser()
}

// ConstantTimeVerifyMissingUser mirrors AuthService.constantTimeVerifyMissingUser().
func (authServiceNamespace) ConstantTimeVerifyMissingUser() bool {
	return ConstantTimeVerify(authServiceDummyBcryptPassword, authServiceDummyBcryptHash, true)
}

func authServiceCachedJWTSecret() (string, bool) {
	authServiceJWTSecretMu.RLock()
	defer authServiceJWTSecretMu.RUnlock()

	if authServiceJWTSecret == "" {
		return "", false
	}

	return authServiceJWTSecret, true
}

func authServiceSetJWTSecret(secret string) {
	authServiceJWTSecretMu.Lock()
	authServiceJWTSecret = secret
	authServiceJWTSecretMu.Unlock()
}

func authServiceStartBlacklistCleanup() {
	authServiceCleanupOnce.Do(func() {
		ticker := time.NewTicker(authServiceBlacklistCleanupInterval)

		go func() {
			for range ticker.C {
				now := time.Now().UnixMilli()

				authServiceBlacklistMu.Lock()
				for hash, expiry := range authServiceTokenBlacklist {
					if now > expiry {
						delete(authServiceTokenBlacklist, hash)
					}
				}
				authServiceBlacklistMu.Unlock()
			}
		}()
	})
}

func authServiceGenerateSecretKey() string {
	return authServiceRandomHex(64)
}

func authServiceTokenExpiryDuration() time.Duration {
	// TODO(refactor-go): AUTH_CONFIG should be provided by
	// golang/src/process/webserver/config/constants.go.
	duration, err := time.ParseDuration(webconfig.AUTH_CONFIG.TOKEN.SESSION_EXPIRY)
	if err != nil {
		panic(fmt.Errorf("invalid AUTH_CONFIG.TOKEN.SESSION_EXPIRY: %w", err))
	}

	return duration
}

func authServiceDefaultBlacklistExpiry() int64 {
	// TODO(refactor-go): AUTH_CONFIG should be provided by
	// golang/src/process/webserver/config/constants.go.
	return time.Now().UnixMilli() + int64(webconfig.AUTH_CONFIG.TOKEN.COOKIE_MAX_AGE)
}

func authServiceSignToken(payload rawTokenPayload, secret string) string {
	headerJSON, err := json.Marshal(jwtHeader{
		Alg:  "HS256",
		Type: "JWT",
	})
	if err != nil {
		panic(err)
	}

	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}

	headerSegment := base64.RawURLEncoding.EncodeToString(headerJSON)
	payloadSegment := base64.RawURLEncoding.EncodeToString(payloadJSON)
	signingInput := headerSegment + "." + payloadSegment
	signatureSegment := base64.RawURLEncoding.EncodeToString(authServiceSignHS256(signingInput, secret))

	return signingInput + "." + signatureSegment
}

func authServiceVerifySignedToken(token string) (*TokenPayload, error) {
	headerSegment, payloadSegment, signatureSegment, err := authServiceSplitToken(token)
	if err != nil {
		return nil, err
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(headerSegment)
	if err != nil {
		return nil, authServiceNewTokenValidationError(
			tokenValidationErrorMalformed,
			"invalid JWT header encoding",
			err,
		)
	}

	var header jwtHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return nil, authServiceNewTokenValidationError(
			tokenValidationErrorMalformed,
			"invalid JWT header payload",
			err,
		)
	}

	if header.Alg != "HS256" {
		return nil, authServiceNewTokenValidationError(
			tokenValidationErrorInvalidAlgorithm,
			"unsupported JWT signing algorithm",
			nil,
		)
	}

	signatureBytes, err := base64.RawURLEncoding.DecodeString(signatureSegment)
	if err != nil {
		return nil, authServiceNewTokenValidationError(
			tokenValidationErrorMalformed,
			"invalid JWT signature encoding",
			err,
		)
	}

	signingInput := headerSegment + "." + payloadSegment
	expectedSignature := authServiceSignHS256(signingInput, GetJWTSecret())
	if !hmac.Equal(signatureBytes, expectedSignature) {
		return nil, authServiceNewTokenValidationError(
			tokenValidationErrorInvalidSignature,
			"invalid JWT signature",
			nil,
		)
	}

	rawClaims, err := authServiceDecodeTokenPayloadFromSegment(payloadSegment)
	if err != nil {
		return nil, err
	}

	now := time.Now().Unix()
	if rawClaims.Nbf != nil && now < *rawClaims.Nbf {
		return nil, authServiceNewTokenValidationError(
			tokenValidationErrorNotBefore,
			"token is not active yet",
			nil,
		)
	}

	if rawClaims.Exp != nil && now >= *rawClaims.Exp {
		return nil, authServiceNewTokenValidationError(
			tokenValidationErrorExpired,
			"token expired",
			nil,
		)
	}

	if rawClaims.Issuer != authServiceTokenIssuer {
		return nil, authServiceNewTokenValidationError(
			tokenValidationErrorInvalidIssuer,
			"invalid token issuer",
			nil,
		)
	}

	if !authServiceAudienceMatches(rawClaims.Audience, authServiceTokenAudience) {
		return nil, authServiceNewTokenValidationError(
			tokenValidationErrorInvalidAudience,
			"invalid token audience",
			nil,
		)
	}

	userID := authServiceNormalizeUserID(rawClaims.UserID)
	if userID == "" || rawClaims.Username == "" {
		return nil, authServiceNewTokenValidationError(
			tokenValidationErrorInvalidPayload,
			"token payload is missing required fields",
			nil,
		)
	}

	return &TokenPayload{
		UserID:   userID,
		Username: rawClaims.Username,
		Iat:      rawClaims.Iat,
		Exp:      rawClaims.Exp,
	}, nil
}

func authServiceSplitToken(token string) (string, string, string, error) {
	segments := strings.Split(token, ".")
	if len(segments) != 3 {
		return "", "", "", authServiceNewTokenValidationError(
			tokenValidationErrorMalformed,
			"invalid JWT format",
			nil,
		)
	}

	return segments[0], segments[1], segments[2], nil
}

func authServiceDecodeTokenPayload(token string) *rawTokenPayload {
	_, payloadSegment, _, err := authServiceSplitToken(token)
	if err != nil {
		return nil
	}

	claims, decodeErr := authServiceDecodeTokenPayloadFromSegment(payloadSegment)
	if decodeErr != nil {
		return nil
	}

	return claims
}

func authServiceDecodeTokenPayloadFromSegment(payloadSegment string) (*rawTokenPayload, error) {
	payloadBytes, err := base64.RawURLEncoding.DecodeString(payloadSegment)
	if err != nil {
		return nil, authServiceNewTokenValidationError(
			tokenValidationErrorMalformed,
			"invalid JWT payload encoding",
			err,
		)
	}

	decoder := json.NewDecoder(bytes.NewReader(payloadBytes))
	decoder.UseNumber()

	var payload rawTokenPayload
	if err := decoder.Decode(&payload); err != nil {
		return nil, authServiceNewTokenValidationError(
			tokenValidationErrorMalformed,
			"invalid JWT payload",
			err,
		)
	}

	return &payload, nil
}

func authServiceNewTokenValidationError(
	kind tokenValidationErrorKind,
	message string,
	cause error,
) error {
	return &tokenValidationError{
		kind:    kind,
		message: message,
		cause:   cause,
	}
}

func authServiceIsTokenValidationError(err error) bool {
	var validationError *tokenValidationError
	return errors.As(err, &validationError)
}

func authServiceIsTokenExpiredError(err error) bool {
	var validationError *tokenValidationError
	if !errors.As(err, &validationError) {
		return false
	}

	return validationError.kind == tokenValidationErrorExpired
}

func authServiceAudienceMatches(rawAudience any, expected string) bool {
	switch value := rawAudience.(type) {
	case string:
		return value == expected
	case []any:
		for _, item := range value {
			if audience, ok := item.(string); ok && audience == expected {
				return true
			}
		}
	case []string:
		for _, audience := range value {
			if audience == expected {
				return true
			}
		}
	case nil:
		return false
	}

	return false
}

func authServiceNormalizeUserID(rawID any) string {
	switch value := rawID.(type) {
	case string:
		return value
	case json.Number:
		if integerValue, err := value.Int64(); err == nil {
			return strconv.FormatInt(integerValue, 10)
		}
		return value.String()
	case int:
		return strconv.Itoa(value)
	case int8:
		return strconv.FormatInt(int64(value), 10)
	case int16:
		return strconv.FormatInt(int64(value), 10)
	case int32:
		return strconv.FormatInt(int64(value), 10)
	case int64:
		return strconv.FormatInt(value, 10)
	case uint:
		return strconv.FormatUint(uint64(value), 10)
	case uint8:
		return strconv.FormatUint(uint64(value), 10)
	case uint16:
		return strconv.FormatUint(uint64(value), 10)
	case uint32:
		return strconv.FormatUint(uint64(value), 10)
	case uint64:
		return strconv.FormatUint(value, 10)
	case float32:
		return authServiceFormatFloatID(float64(value))
	case float64:
		return authServiceFormatFloatID(value)
	case nil:
		return ""
	default:
		return fmt.Sprint(value)
	}
}

func authServiceFormatFloatID(value float64) string {
	if math.Trunc(value) == value {
		return strconv.FormatInt(int64(value), 10)
	}

	return strconv.FormatFloat(value, 'f', -1, 64)
}

func authServiceHashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func authServiceTimingSafeCompare(provided string, expected string) bool {
	maxLength := len(provided)
	if len(expected) > maxLength {
		maxLength = len(expected)
	}

	providedBytes := bytes.Repeat([]byte{'0'}, maxLength)
	expectedBytes := bytes.Repeat([]byte{'0'}, maxLength)
	copy(providedBytes, []byte(provided))
	copy(expectedBytes, []byte(expected))

	return subtle.ConstantTimeCompare(providedBytes, expectedBytes) == 1
}

func authServiceRandomInt(maxExclusive int) int {
	if maxExclusive <= 0 {
		panic("authServiceRandomInt: maxExclusive must be greater than 0")
	}

	value, err := crand.Int(crand.Reader, big.NewInt(int64(maxExclusive)))
	if err != nil {
		panic(err)
	}

	return int(value.Int64())
}

func authServiceRandomIntRange(minInclusive int, maxExclusive int) int {
	if maxExclusive <= minInclusive {
		panic("authServiceRandomIntRange: invalid range")
	}

	return minInclusive + authServiceRandomInt(maxExclusive-minInclusive)
}

func authServiceRandomChar(charset string) byte {
	return charset[authServiceRandomInt(len(charset))]
}

func authServiceRandomHex(size int) string {
	buffer := make([]byte, size)
	if _, err := crand.Read(buffer); err != nil {
		panic(err)
	}

	return hex.EncodeToString(buffer)
}

func authServiceSignHS256(signingInput string, secret string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	if _, err := mac.Write([]byte(signingInput)); err != nil {
		panic(err)
	}

	return mac.Sum(nil)
}
