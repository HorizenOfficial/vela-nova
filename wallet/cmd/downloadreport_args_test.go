package cmd

import (
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestDownloadReportArgs(t *testing.T) {
	for _, tc := range []struct {
		name        string
		args        []string
		wantDecrypt bool
		invalid     bool
	}{
		{name: "default", wantDecrypt: true},
		{name: "bare_flag", args: []string{"--decrypt"}, wantDecrypt: true},
		{name: "explicit_true", args: []string{"--decrypt=true"}, wantDecrypt: true},
		{name: "keep_encrypted", args: []string{"--decrypt=false"}},
		{name: "separate_false", args: []string{"--decrypt", "false"}, invalid: true},
		{name: "separate_true", args: []string{"--decrypt", "true"}, invalid: true},
		{name: "separate_zero", args: []string{"--decrypt", "0"}, invalid: true},
		{name: "extra_argument", args: []string{"--decrypt=false", "extra"}, invalid: true},
		{name: "after_separator", args: []string{"--", "false"}, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := NewDownloadReportCommand(&app.Config{}, nil)
			cmd := report.Command()
			cmd.SetArgs(append([]string{"--report-id", "report", "--dest", "my report.json"}, tc.args...))
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			// Exercise Cobra's flag parsing and argument checks without fetching a report.
			ran := false
			cmd.RunE = func(*cobra.Command, []string) error {
				ran = true
				return nil
			}
			err := cmd.Execute()
			if tc.invalid {
				require.False(t, ran)
				require.ErrorContains(t, err, "--decrypt=false")
				return
			}
			require.NoError(t, err)
			require.True(t, ran)
			require.Equal(t, tc.wantDecrypt, report.decrypt)
			require.Equal(t, "report", report.reportID)
			require.Equal(t, "my report.json", report.destPath)
		})
	}
}
