package main

import (
	"flag"
	"io"
	"testing"
)

func TestDaemonSolModelDefaultsEnvAndExplicitOverride(t *testing.T) {
	cases := []struct {
		name, env string
		args      []string
		want      string
	}{
		{name: "default", want: "gpt-6.1-sol"},
		{name: "environment", env: " gpt-local-explicit ", want: "gpt-local-explicit"},
		{name: "flag overrides environment", env: "gpt-env", args: []string{"--sol-model", "gpt-6.1-sol"}, want: "gpt-6.1-sol"},
		{name: "explicit empty preserves native config", env: "gpt-env", args: []string{"--sol-model", ""}, want: ""},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("YIA_LINK_SOL_MODEL", test.env)
			fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
			fs.SetOutput(io.Discard)
			model := bindDaemonSolModel(fs)
			if err := fs.Parse(test.args); err != nil {
				t.Fatal(err)
			}
			if *model != test.want {
				t.Fatalf("model=%q want=%q", *model, test.want)
			}
		})
	}
}
