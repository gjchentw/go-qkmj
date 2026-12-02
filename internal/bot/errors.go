package bot

import "errors"

// AINotConfiguredMessage is the standard Traditional Chinese message presented to users
// (for example when invoking /ai) while GEMINI_API_KEY is not configured.
const AINotConfiguredMessage = "目前未配置 AI 功能"

// Sentinel errors returned by internal/bot constructors and runtime operations.
var (
	ErrAINotConfigured = errors.New("ai is not configured: GEMINI_API_KEY is required")
	ErrNoAvailableBot  = errors.New("no available ai bot in pool")
	ErrInvalidConfig   = errors.New("invalid bot configuration")
	ErrEmptyOptions    = errors.New("decision request has no legal candidate options")
)
