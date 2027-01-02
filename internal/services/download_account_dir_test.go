package services

import (
	"testing"

	"wx_channel/internal/adapter"
	"wx_channel/internal/database/model"
)

func TestAccountDownloadFolder(t *testing.T) {
	cases := []struct {
		name     string
		info     *adapter.DownloadTaskResult
		expected string
	}{
		{
			name:     "nil info",
			info:     nil,
			expected: "",
		},
		{
			name: "wxchannels nickname",
			info: &adapter.DownloadTaskResult{
				Account: &model.Account{PlatformId: "wxchannels", Nickname: "人民日报"},
			},
			expected: "人民日报",
		},
		{
			name: "wxchannels fallback username",
			info: &adapter.DownloadTaskResult{
				Account: &model.Account{PlatformId: "wxchannels", ExternalId: "sph123@finder"},
			},
			expected: "sph123@finder",
		},
		{
			name: "sanitizes invalid characters",
			info: &adapter.DownloadTaskResult{
				Account: &model.Account{PlatformId: "wxchannels", Nickname: `a/b:c*?"<>|`},
			},
			expected: "a_b_c______",
		},
		{
			name: "reserved windows name",
			info: &adapter.DownloadTaskResult{
				Account: &model.Account{PlatformId: "wxchannels", Nickname: "CON"},
			},
			expected: "_CON",
		},
		{
			name: "other platform unchanged",
			info: &adapter.DownloadTaskResult{
				Account: &model.Account{PlatformId: "douyin", Nickname: "人民日报"},
			},
			expected: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := account_download_folder(tc.info); got != tc.expected {
				t.Fatalf("got %q want %q", got, tc.expected)
			}
		})
	}
}
