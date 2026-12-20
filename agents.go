package nxydev

import _ "embed"

// ReviewerAgent and ReviewerQuickAgent are agents/reviewer.md and agents/reviewer-quick.md as they
// are: the only source of the default model and effort of the isolated reviewer.
//
//go:embed agents/reviewer.md
var ReviewerAgent string

//go:embed agents/reviewer-quick.md
var ReviewerQuickAgent string
