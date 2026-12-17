package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/spf13/cobra"
	"kcl-lang.io/cli/pkg/artifacthub"
)

const (
	modSearchDesc = `This command searches the kcl modules published on Artifact Hub
(https://artifacthub.io) and shows the most relevant ones first, at most 20 of
them unless '--limit' is set. Without a keyword, it searches all the modules.

Several keywords find the modules that match all of them. With 'or' between
them, they find the modules that match at least one of them.

The modules of https://github.com/kcl-lang/modules are in the default registry,
so 'kcl mod add <name>' adds the latest version of them. The page of a module,
at its URL, describes how to add the modules of other publishers.
`
	modSearchExample = `  # Search the modules for "k8s"
  kcl mod search k8s

  # Search the modules that match both "network" and "policy"
  kcl mod search network policy

  # Search the modules that match "k8s" but not "config"
  kcl mod search "k8s -config"

  # Show up to 100 modules
  kcl mod search --limit 100

  # Search the modules and output JSON
  kcl mod search k8s --output json

  # Search the modules on another Artifact Hub instance
  kcl mod search k8s --endpoint https://hub.example.com`

	// maxSearchDescWidth is the maximum number of characters of a description
	// in the text output.
	maxSearchDescWidth = 60
)

// modSearchOptions are the options of the mod search command.
type modSearchOptions struct {
	endpoint string
	limit    int
	output   string
}

// NewModSearchCmd returns the mod search command.
func NewModSearchCmd() *cobra.Command {
	o := &modSearchOptions{}
	cmd := &cobra.Command{
		Use:     "search [keyword]...",
		Short:   "search modules on Artifact Hub",
		Long:    modSearchDesc,
		Example: modSearchExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			return modSearch(cmd, o, args)
		},
		SilenceUsage: true,
	}

	cmd.Flags().StringVar(&o.endpoint, "endpoint", artifacthub.DefaultEndpoint, "the URL of the Artifact Hub instance to search")
	cmd.Flags().IntVar(&o.limit, "limit", 20, "the maximum number of modules to show")
	cmd.Flags().StringVar(&o.output, "output", "text", "the output format (text or json)")

	return cmd
}

// modSearch searches the modules that match the keywords and prints them to
// the output of cmd.
func modSearch(cmd *cobra.Command, o *modSearchOptions, keywords []string) error {
	if o.limit < 1 {
		return fmt.Errorf("invalid limit '%d', expected a positive number", o.limit)
	}
	if o.output != "text" && o.output != "json" {
		return fmt.Errorf("invalid output format '%s', expected one of: text, json", o.output)
	}

	hub, err := artifacthub.NewClient(o.endpoint)
	if err != nil {
		return err
	}
	modules, total, err := hub.Search(strings.Join(keywords, " "), o.limit)
	if err != nil {
		return err
	}

	if o.output == "json" {
		err = printModulesJSON(cmd.OutOrStdout(), modules)
	} else {
		err = printModulesText(cmd.OutOrStdout(), modules)
	}
	if err != nil {
		return err
	}
	// Print the hint to the error output, so that the output has only the
	// modules.
	if len(modules) < total && !quiet {
		fmt.Fprintf(cmd.ErrOrStderr(), "%d of %d modules are shown, use '--limit' to show more\n", len(modules), total)
	}
	return nil
}

// printModulesJSON prints the modules to w as a JSON array.
func printModulesJSON(w io.Writer, modules []artifacthub.Module) error {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(modules)
}

// printModulesText prints the modules to w as a table.
func printModulesText(w io.Writer, modules []artifacthub.Module) error {
	if len(modules) == 0 {
		_, err := fmt.Fprintln(w, "no modules found")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tVERSION\tDESCRIPTION\tURL")
	for _, m := range modules {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", m.Name, m.Version, shortDescription(m.Description), m.URL)
	}
	return tw.Flush()
}

// shortDescription returns the description on one line, without control
// characters and cut to maxSearchDescWidth characters.
func shortDescription(description string) string {
	description = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, description)
	runes := []rune(strings.Join(strings.Fields(description), " "))
	if len(runes) <= maxSearchDescWidth {
		return string(runes)
	}
	return strings.TrimRight(string(runes[:maxSearchDescWidth-3]), " ") + "..."
}
