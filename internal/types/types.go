package types

import "context"

type UpgradeItem struct {
	ID       string         `json:"id"`
	Source   string         `json:"source"`
	Name     string         `json:"name"`
	Current  string         `json:"current"`
	Latest   string         `json:"latest"`
	Hint     string         `json:"hint,omitempty"`
	Meta     map[string]any `json:"meta,omitempty"`
	Pinned   bool           `json:"pinned,omitempty"`
	Disabled bool           `json:"disabled,omitempty"`
}

type UpgradeResult struct {
	Item           UpgradeItem
	OK             bool
	Command        string
	Error          string
	Output         string
	RebootRequired bool
}

type UpgradeOptions struct {
	DryRun bool
}

type Source interface {
	ID() string
	Title() string
	Available(ctx context.Context) (bool, error)
	List(ctx context.Context) ([]UpgradeItem, error)
	Upgrade(ctx context.Context, item UpgradeItem, opts UpgradeOptions) (UpgradeResult, error)
}

type BatchSource interface {
	UpgradeBatch(ctx context.Context, items []UpgradeItem, opts UpgradeOptions) ([]UpgradeResult, error)
}
