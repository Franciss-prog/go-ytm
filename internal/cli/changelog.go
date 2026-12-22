package cli

import (
	"strings"

	"charm.land/glamour/v2"
	"github.com/spf13/cobra"

	ytm "github.com/Franciss-Prog/go-ytm"
)

func newChangelogCmd(a *App) *cobra.Command {
	return &cobra.Command{
		Use:   "changelog",
		Short: "Show the changelog",
		Long:  "Prints CHANGELOG.md, rendered with Glamour on a terminal and as plain markdown when piped.",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			m := a.Mode(false)
			if !m.Styled {
				return a.Print(m, ytm.Changelog)
			}
			out, err := glamour.Render(ytm.Changelog, "dark")
			if err != nil {
				return a.Print(m, ytm.Changelog)
			}
			if !strings.HasSuffix(out, "\n") {
				out += "\n"
			}
			return a.Print(m, out)
		},
	}
}
