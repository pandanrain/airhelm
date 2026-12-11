package proto

// SourcePluginField declares a customizable input parameter rendered by the UI
// and forwarded to the plugin inside the JSON `params` payload.
type SourcePluginField struct {
	Key         string `json:"key" yaml:"key"`
	Label       string `json:"label,omitempty" yaml:"label,omitempty"`
	Placeholder string `json:"placeholder,omitempty" yaml:"placeholder,omitempty"`
	Default     string `json:"default,omitempty" yaml:"default,omitempty"`
	Required    bool   `json:"required,omitempty" yaml:"required,omitempty"`
}

// SourcePluginDescriptor describes a locally installed Airhelm inbox/source plugin
// (e.g. GitHub Issues, Linear, Jira, or a private team tracker under ~/.airhelm/plugins/).
type SourcePluginDescriptor struct {
	ID               string              `json:"id" yaml:"id"`
	Name             string              `json:"name" yaml:"name"`
	Description      string              `json:"description,omitempty" yaml:"description,omitempty"`
	Icon             string              `json:"icon,omitempty" yaml:"icon,omitempty"`
	HasDetail        bool                `json:"hasDetail,omitempty" yaml:"has_detail,omitempty"`
	SupportsQuery    bool                `json:"supportsQuery,omitempty" yaml:"supports_query,omitempty"`
	QueryLabel       string              `json:"queryLabel,omitempty" yaml:"query_label,omitempty"`
	QueryPlaceholder string              `json:"queryPlaceholder,omitempty" yaml:"query_placeholder,omitempty"`
	Fields           []SourcePluginField `json:"fields,omitempty" yaml:"fields,omitempty"`
	PromptTemplate   string              `json:"promptTemplate,omitempty" yaml:"prompt_template,omitempty"`
}

// SourceItem is the unified item format returned by any source plugin.
type SourceItem struct {
	ID          string           `json:"id"`
	PluginID    string           `json:"pluginId,omitempty"`
	Title       string           `json:"title"`
	Summary     string           `json:"summary,omitempty"`
	Body        string           `json:"body,omitempty"`
	Author      string           `json:"author,omitempty"`
	Status      string           `json:"status,omitempty"`
	Severity    string           `json:"severity,omitempty"`
	URL         string           `json:"url,omitempty"`
	Tags        []string         `json:"tags,omitempty"`
	Attachments []TaskAttachment `json:"attachments,omitempty"`
	Meta        map[string]any   `json:"meta,omitempty"`
	UpdatedAt   string           `json:"updatedAt,omitempty"`
}

// SourceQueryResult carries a request-correlated plugin response reported back on heartbeat.
type SourceQueryResult struct {
	RequestID string       `json:"requestId"`
	PluginID  string       `json:"pluginId"`
	Items     []SourceItem `json:"items,omitempty"`
	Item      *SourceItem  `json:"item,omitempty"`
	Error     string       `json:"error,omitempty"`
}
