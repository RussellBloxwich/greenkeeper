package model

import "testing"

func TestPRHealthSnapshot_IsFullyClean(t *testing.T) {
	tests := []struct {
		name     string
		snapshot PRHealthSnapshot
		want     bool
	}{
		{
			name: "fully clean",
			snapshot: PRHealthSnapshot{
				Mergeable:       Mergeable,
				CIFailures:      0,
				CIPending:       0,
				BotCommentCount: 0,
			},
			want: true,
		},
		{
			name: "ci failures",
			snapshot: PRHealthSnapshot{
				Mergeable:  Mergeable,
				CIFailures: 1,
			},
			want: false,
		},
		{
			name: "ci pending",
			snapshot: PRHealthSnapshot{
				Mergeable: Mergeable,
				CIPending: 1,
			},
			want: false,
		},
		{
			name: "conflicting",
			snapshot: PRHealthSnapshot{
				Mergeable: Conflicting,
			},
			want: false,
		},
		{
			name: "bot comments",
			snapshot: PRHealthSnapshot{
				Mergeable:       Mergeable,
				BotCommentCount: 1,
			},
			want: false,
		},
		{
			name: "human comments",
			snapshot: PRHealthSnapshot{
				Mergeable:         Mergeable,
				HumanCommentCount: 1,
			},
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.snapshot.IsFullyClean(); got != tt.want {
				t.Errorf("IsFullyClean() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPRHealthSnapshot_NeedsFixing(t *testing.T) {
	tests := []struct {
		name     string
		snapshot PRHealthSnapshot
		want     bool
	}{
		{
			name: "clean does not need fixing",
			snapshot: PRHealthSnapshot{
				Mergeable: Mergeable,
			},
			want: false,
		},
		{
			name: "ci failures need fixing",
			snapshot: PRHealthSnapshot{
				CIFailures: 2,
				Mergeable:  Mergeable,
			},
			want: true,
		},
		{
			name: "conflicts need fixing",
			snapshot: PRHealthSnapshot{
				Mergeable: Conflicting,
			},
			want: true,
		},
		{
			name: "bot comments need fixing",
			snapshot: PRHealthSnapshot{
				Mergeable:       Mergeable,
				BotCommentCount: 1,
			},
			want: true,
		},
		{
			name: "human comments need fixing",
			snapshot: PRHealthSnapshot{
				Mergeable:         Mergeable,
				HumanCommentCount: 1,
			},
			want: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.snapshot.NeedsFixing(); got != tt.want {
				t.Errorf("NeedsFixing() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNamingConfig_HasContent(t *testing.T) {
	tests := []struct {
		name   string
		config *NamingConfig
		want   bool
	}{
		{"nil config", nil, false},
		{"empty config", &NamingConfig{}, false},
		{"commit style set", &NamingConfig{CommitStyle: "conventional"}, true},
		{"voice set", &NamingConfig{Voice: "terse"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.config.HasContent(); got != tt.want {
				t.Errorf("HasContent() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWatchEntry_WatchKey(t *testing.T) {
	e := WatchEntry{RepoName: "myapp", PRNumber: 123}
	key := e.WatchKey()
	if key.RepoName != "myapp" || key.PRNumber != 123 {
		t.Errorf("WatchKey() = %+v, want {myapp 123}", key)
	}
}
