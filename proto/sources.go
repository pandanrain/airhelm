package proto

import "encoding/json"

// SourcePluginDescriptor describes a locally installed Airhelm inbox/source plugin
// (e.g. GitHub Issues, Linear, Jira, or a private team tracker under ~/.airhelm/plugins/).
// Fields carries the raw JSON array declared in plugin.yaml without binding fixed Go schema structs.
type SourcePluginDescriptor struct {
	ID               string          `json:"id" yaml:"id"`
	Name             string          `json:"name" yaml:"name"`
	Description      string          `json:"description,omitempty" yaml:"description,omitempty"`
	Icon             string          `json:"icon,omitempty" yaml:"icon,omitempty"`
	HasDetail        bool            `json:"hasDetail,omitempty" yaml:"has_detail,omitempty"`
	SupportsQuery    bool            `json:"supportsQuery,omitempty" yaml:"supports_query,omitempty"`
	QueryLabel       string          `json:"queryLabel,omitempty" yaml:"query_label,omitempty"`
	QueryPlaceholder string          `json:"queryPlaceholder,omitempty" yaml:"query_placeholder,omitempty"`
	Fields           json.RawMessage `json:"fields,omitempty" yaml:"-"`
	PromptTemplate   string          `json:"promptTemplate,omitempty" yaml:"prompt_template,omitempty"`
	HasUI            bool            `json:"hasUI,omitempty" yaml:"-"`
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
	RequestID string          `json:"requestId"`
	PluginID  string          `json:"pluginId"`
	Items     []SourceItem    `json:"items,omitempty"`
	Meta      json.RawMessage `json:"meta,omitempty"`
	Item      *SourceItem     `json:"item,omitempty"`
	HTML      string          `json:"html,omitempty"`
	Hash      string          `json:"hash,omitempty"`
	Error     string          `json:"error,omitempty"`
}
