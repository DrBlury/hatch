package commands

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

// Complete comma-separated tools as well as ordinary single-choice flags.
func complete(cmd *cobra.Command, flag string, choices []string) {
	err := cmd.RegisterFlagCompletionFunc(flag, func(_ *cobra.Command, _ []string, partial string) ([]string, cobra.ShellCompDirective) {
		prefix := ""
		if flag == "tools" || flag == "set" || flag == "port" {
			prefix = partial[:strings.LastIndex(partial, ",")+1]
		}
		prior := strings.Split(prefix, ",")
		var suggestions []string
		for _, choice := range choices {
			if strings.HasPrefix(prefix+choice, partial) && !slices.Contains(prior, choice) {
				suggestions = append(suggestions, prefix+choice)
			}
		}
		return suggestions, cobra.ShellCompDirectiveNoFileComp
	})
	if err != nil {
		panic(err)
	} // a missing or duplicate flag is a programming error
}
