package diagnostic

// Structured Owift diagnostic codes (aligned with doc/Owift-Improvement-Ideas.md).
const (
	// E1xxx: Lexer & Parser
	CodeLexError   = "E1001"
	CodeParseError = "E1002"

	// E2xxx: Type & Optional/Nil
	CodeTypeError = "E2001"

	// E3xxx: Mutability, Scope & Shadowing
	CodeScopeError     = "E3001"
	CodeImmutableError = "E3002"

	// E4xxx: Error Handling / Taint Analysis
	CodeUncheckedError = "E4001"

	// E5xxx: @noarc & Pure POD object safety
	CodeNoARCError = "E5001"
	CodePODError   = "E5002"

	// E6xxx: Module / Import / Visibility
	CodeModuleError     = "E6001"
	CodeVisibilityError = "E6002"

	// W2xxx: Actionable Warnings
	CodeUnusedReturn = "W2001"
	CodeUnreachArm   = "W2002"
	CodeLargePODCopy = "W2003"
)
