package guard

// Rule forbids kui- or data-kui- prefixes when styles.prefix is not configured in krewire.yaml.
var Rule = struct {
	ID          string
	Description string
	Pattern     string
	Include     []string
	Exclude     []string
	Severity    string
	Message     string
}{
	ID:          "KUI-NO-UNCONFIGURED-PREFIX",
	Description: "Forbid kui- or data-kui- prefixes when styles.prefix is not configured in krewire.yaml",
	Pattern:     `(data-kui-|\bkui-)`,
	Include:     []string{"*.kiw", "*.html", "*.css", "*.ts", "*.js", "*.mjs", "*.json"},
	Exclude:     []string{"guard/*", "krewire.yaml", "mcp/*", "docs/*"},
	Severity:    "error",
	Message:     "Do not use kui- or data-kui- prefix when styles.prefix is not configured in krewire.yaml.",
}
