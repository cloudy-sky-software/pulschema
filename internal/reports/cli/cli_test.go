// Copyright 2026, Cloudy Sky Software.

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cloudy-sky-software/pulschema/pkg"
)

func TestRun(t *testing.T) {
	dir := t.TempDir()
	dest, html := filepath.Join(dir, "result.json"), filepath.Join(dir, "result.html")
	args := []string{"-package", "sample", "-actions", "-report", dest, "-html", html}
	read := func() pkg.ConversionReport {
		var r pkg.ConversionReport
		b, err := os.ReadFile(dest)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(b, &r))
		return r
	}
	require.Equal(t, 0, Run(append(args, "../../../pkg/testdata/action_invokes.yml")))
	r := read()
	require.Empty(t, r.Errors)
	require.Len(t, r.Operations, 4)
	require.NotEmpty(t, r.Diagnostics)
	require.Equal(t, "actionInvoke", r.Diagnostics[0].Code)
	const action = "sample:fakeresource/v2:executeFakeResourceAction"
	require.Equal(t, action, r.Operations[3].Outputs[0].Token)
	require.Equal(t, "invoke", r.Operations[3].Outputs[0].Kind)
	b, err := os.ReadFile(html)
	require.NoError(t, err)
	require.Contains(t, string(b), action)
	require.Equal(t, 1, Run(append(args, filepath.Join(dir, "missing.yaml"))))
	require.NotEmpty(t, read().Errors)
	require.Empty(t, read().Operations)
	require.Equal(t, 2, Run(append(args, dest)))
}
