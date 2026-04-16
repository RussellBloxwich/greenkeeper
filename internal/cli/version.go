package cli

import "encoding/json"

func runVersion(app *App, args []string) error {
	if app.Opts.JSON {
		enc := json.NewEncoder(app.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]string{
			"version":    Version,
			"commit":     Commit,
			"build_date": BuildDate,
		})
	}

	app.Printf("greenkeeper %s\n", Version)
	app.Printf("  commit:  %s\n", Commit)
	app.Printf("  built:   %s\n", BuildDate)
	return nil
}
