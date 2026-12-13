package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/jonasrdl/bookmark-sync/internal/bookmark"
	"github.com/jonasrdl/bookmark-sync/internal/browser"
	"github.com/jonasrdl/bookmark-sync/internal/browser/chromium"
	"github.com/jonasrdl/bookmark-sync/internal/browser/firefox"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func browsers() []browser.Browser {
	list := make([]browser.Browser, 0, len(chromium.Variants)+1)
	for _, v := range chromium.Variants {
		list = append(list, chromium.New(v))
	}
	return append(list, firefox.New())
}

var aliases = map[string]string{
	"google-chrome":  "chrome",
	"microsoft-edge": "edge",
	"brave-browser":  "brave",
	"ff":             "firefox",
}

func findBrowser(name string) (browser.Browser, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if a, ok := aliases[name]; ok {
		name = a
	}
	names := make([]string, 0, 6)
	for _, b := range browsers() {
		if b.Name() == name {
			return b, nil
		}
		names = append(names, b.Name())
	}
	return nil, fmt.Errorf("unknown browser %q (supported: %s)", name, strings.Join(names, ", "))
}

func main() {
	if err := newRootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", explain(err))
		os.Exit(1)
	}
}

func explain(err error) string {
	msg := err.Error()
	if errors.Is(err, os.ErrPermission) && runtime.GOOS == "darwin" {
		msg += "\nHint: macOS protects browser data. Grant your terminal \"Full Disk Access\" " +
			"in System Settings > Privacy & Security."
	}
	return msg
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "bookmark-sync",
		Short:         "Sync bookmarks between browsers",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(newSyncCmd(), newListProfilesCmd(), newListBrowsersCmd())
	return root
}

type syncOptions struct {
	from, to                   string
	sourceProfile, destProfile string
	dryRun, verbose            bool
}

func newSyncCmd() *cobra.Command {
	var o syncOptions
	cmd := &cobra.Command{
		Use:   "sync --from=<browser> --to=<browser>",
		Short: "Copy bookmarks that are missing in the destination browser from the source browser",
		Long: `Copies all bookmarks of the source browser that do not exist in the destination
browser yet (compared by URL). The folder structure is kept. Nothing is deleted
or changed in the destination, and a backup is created before writing.

The destination browser has to be closed. The source browser may be running.`,
		Example: `  bookmark-sync sync --from=chrome --to=firefox
  bookmark-sync sync --from=firefox --to=brave --dry-run
  bookmark-sync sync --from=chrome --source-profile="Profile 1" --to=chrome --dest-profile=Default`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runSync(cmd.OutOrStdout(), o)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.from, "from", "", "source browser")
	f.StringVar(&o.to, "to", "", "destination browser")
	f.StringVar(&o.sourceProfile, "source-profile", "", "source profile (directory or display name, default: the browser's default profile)")
	f.StringVar(&o.destProfile, "dest-profile", "", "destination profile (directory or display name, default: the browser's default profile)")
	f.BoolVarP(&o.dryRun, "dry-run", "n", false, "only show what would be added")
	f.BoolVarP(&o.verbose, "verbose", "v", false, "list every added bookmark")
	_ = cmd.MarkFlagRequired("from")
	_ = cmd.MarkFlagRequired("to")
	return cmd
}

func runSync(out io.Writer, o syncOptions) error {
	src, err := findBrowser(o.from)
	if err != nil {
		return err
	}
	dst, err := findBrowser(o.to)
	if err != nil {
		return err
	}
	srcProfile, err := browser.FindProfile(src, o.sourceProfile)
	if err != nil {
		return err
	}
	dstProfile, err := browser.FindProfile(dst, o.destProfile)
	if err != nil {
		return err
	}
	if srcProfile.Path == dstProfile.Path {
		return errors.New("source and destination are the same profile")
	}

	srcTree, err := src.Read(srcProfile)
	if err != nil {
		return fmt.Errorf("reading %s bookmarks: %w", src.DisplayName(), err)
	}
	var (
		dstTree *bookmark.Tree
		known   []string
		store   browser.Store
	)
	if o.dryRun {
		if dstTree, err = dst.Read(dstProfile); err != nil {
			return fmt.Errorf("reading %s bookmarks: %w", dst.DisplayName(), err)
		}
	} else {
		if store, err = dst.Open(dstProfile); err != nil {
			return fmt.Errorf("opening %s bookmarks: %w", dst.DisplayName(), err)
		}
		defer store.Close() //nolint:errcheck
		dstTree, known = store.Tree(), store.Known()
	}

	res := bookmark.Merge(dstTree, srcTree, bookmark.Options{Accept: dst.Accepts, Known: known})

	fmt.Fprintf(out, "%s (%s) -> %s (%s)\n", src.DisplayName(), srcProfile, dst.DisplayName(), dstProfile)
	if o.verbose || o.dryRun {
		for _, a := range res.Added {
			title := a.Title
			if title == "" {
				title = "(untitled)"
			}
			fmt.Fprintf(out, "  + %s/%s  <%s>\n", a.Path, title, a.URL)
		}
	}
	summary := fmt.Sprintf("%d new bookmark(s), %d new folder(s)", len(res.Added), res.Folders)
	if res.Skipped > 0 {
		summary += fmt.Sprintf(", %d skipped (not supported by %s)", res.Skipped, dst.DisplayName())
	}

	switch {
	case o.dryRun:
		fmt.Fprintf(out, "Dry run: %s would be added.\n", summary)
		return nil
	case len(res.Added) == 0:
		fmt.Fprintln(out, "Already in sync, nothing to do.")
		return nil
	}

	backup, err := store.Save()
	if err != nil {
		return fmt.Errorf("writing %s bookmarks: %w", dst.DisplayName(), err)
	}
	fmt.Fprintf(out, "Added %s.\n", summary)
	if backup != "" {
		fmt.Fprintf(out, "Backup of the previous bookmarks: %s\n", backup)
	}
	return nil
}

func newListProfilesCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:     "list-profiles --browser=<browser>",
		Short:   "List the profiles of a browser",
		Example: "  bookmark-sync list-profiles --browser=firefox",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			b, err := findBrowser(name)
			if err != nil {
				return err
			}
			profiles, err := b.Profiles()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if len(profiles) == 0 {
				fmt.Fprintf(out, "No %s profiles found in %s\n", b.DisplayName(), b.DataDir())
				return nil
			}
			w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "PROFILE\tNAME\tDEFAULT\tPATH")
			for _, p := range profiles {
				def := ""
				if p.Default {
					def = "yes"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", p.ID, p.Name, def, p.Path)
			}
			return w.Flush()
		},
	}
	cmd.Flags().StringVar(&name, "browser", "", "browser to list the profiles of")
	_ = cmd.MarkFlagRequired("browser")
	return cmd
}

func newListBrowsersCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list-browsers",
		Short: "List the supported browsers and whether they were found",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "BROWSER\tNAME\tPROFILES\tDATA DIRECTORY")
			for _, b := range browsers() {
				count := "-"
				profiles, err := b.Profiles()
				switch {
				case errors.Is(err, os.ErrPermission):
					count = "no access"
				case err != nil:
					count = "error: " + err.Error()
				case len(profiles) > 0:
					count = fmt.Sprint(len(profiles))
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", b.Name(), b.DisplayName(), count, b.DataDir())
			}
			return w.Flush()
		},
	}
}
