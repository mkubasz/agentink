package clikit

import "flag"

// ParseInterspersed parses fs over args, allowing flags before and after the
// positional arguments while respecting `--` as end-of-flags.
func ParseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string

	for len(args) > 0 {
		if args[0] == "--" {
			positional = append(positional, args[1:]...)

			return positional, nil
		}

		if err := fs.Parse(args); err != nil {
			return nil, err //nolint:wrapcheck // the caller turns it into a usage error
		}

		rest := fs.Args()
		if len(rest) == 0 {
			return positional, nil
		}

		// If fs.Parse stopped because of "--", every remaining arg is positional.
		consumed := len(args) - len(rest)
		if consumed > 0 && args[consumed-1] == "--" {
			positional = append(positional, rest...)

			return positional, nil
		}

		positional = append(positional, rest[0])
		args = rest[1:]
	}

	return positional, nil
}
