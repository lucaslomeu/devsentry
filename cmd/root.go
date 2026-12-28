package cmd

import (
	"fmt"
	"os"
	"strings"

	"devsentry/internal/clierr"
	"devsentry/internal/ui"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var rootCmd = &cobra.Command{
	Use:           "devsentry",
	Short:         "Devsentry CLI",
	Long:          "Devsentry is a command-line interface tool for managing and monitoring development environments.",
	Version:       Version,
	Args:          func(cmd *cobra.Command, args []string) error { return usageArgs("devsentry", args) },
	SilenceErrors: true,
	SilenceUsage:  true,
	RunE:          runRootCmd,
}

var quiet bool
var forceColor bool

func runRootCmd(cmd *cobra.Command, args []string) error {
	if quiet {
		return nil
	}
	if cmd.InOrStdin() == os.Stdin && cmd.OutOrStdout() == os.Stdout &&
		os.Getenv("TERM") != "dumb" && os.Getenv("TERM") != "" &&
		term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) {
		return ui.Run(cmd.Context(), Version, newOutputStyle(os.Stdout).color)
	}
	out := cmd.OutOrStdout()
	style := newOutputStyle(out)
	fmt.Fprintln(out, style.title("Devsentry"))
	fmt.Fprintln(out, style.muted("Development environment toolkit"))
	fmt.Fprintln(out)
	fmt.Fprintln(out, style.section("Quick actions"))
	fmt.Fprintf(out, "  %s  %s\n", style.info("devsentry docker"), "Docker overview")
	fmt.Fprintf(out, "  %s  %s\n", style.info("devsentry clean"), "Preview safe cleanup")
	fmt.Fprintf(out, "  %s  %s\n", style.info("devsentry status"), "Inspect macOS status")
	fmt.Fprintln(out)
	fmt.Fprintln(out, style.muted("Use 'devsentry --help' for all commands."))
	return nil
}

func init() {
	rootCmd.CompletionOptions.DisableDefaultCmd = true
	rootCmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return clierr.Wrap(clierr.ErrUsage, err)
	})
	rootCmd.PersistentFlags().BoolVar(&forceColor, "color", false, "Enable colors even when NO_COLOR is set")
	rootCmd.PersistentFlags().BoolVar(&quiet, "quiet", false, "Suppress successful human-readable output")
	rootCmd.SetVersionTemplate("devsentry version: {{.Version}}\n")
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(dockerCmd)
	rootCmd.AddCommand(statusCmd)
	rootCmd.AddCommand(cleanCmd)
	rootCmd.AddCommand(lsAliasCmd)
	rootCmd.AddCommand(summaryAliasCmd)
	rootCmd.AddCommand(topAliasCmd)
}

func Execute() error {
	err := rootCmd.Execute()
	if err == nil {
		return nil
	}
	if strings.Contains(err.Error(), "unknown command") {
		return clierr.Wrap(clierr.ErrUsage, err)
	}
	return err
}
