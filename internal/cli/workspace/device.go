package workspace

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func (c *cli) device(args []string) error {
	if len(args) == 0 {
		return clikit.Usage("device needs a subcommand: add, revoke or list")
	}

	switch args[0] {
	case clikit.SubAdd:
		return c.deviceAdd(args[1:])
	case "revoke":
		return c.deviceRevoke(args[1:])
	case clikit.SubList:
		return c.deviceList()
	default:
		return clikit.Usage(fmt.Sprintf("unknown device subcommand %q", args[0]))
	}
}

// deviceAdd registers a reader and prints its token exactly once: the owner
// types the device name and the token into the reader's WebDAV client.
func (c *cli) deviceAdd(args []string) error {
	fs := flag.NewFlagSet("agentink-cli device add", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	profile := fs.String("profile", "", "device profile (default supernote-manta for a reader, shell for a client)")
	kind := fs.String("kind", "", "reader (WebDAV, the default) or client (bearer token for the remote listener)")
	tenant := fs.String("tenant-profile", "", "bind a client token to this tenancy profile (default: the default profile)")
	user := fs.String("user", "", "the tenancy user of --tenant-profile (default owner)")

	var projects clikit.MultiFlag

	fs.Var(&projects, "project", "a project the reader may see (repeatable)")

	positional, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(positional) != 1 {
		return clikit.Usage("device add takes one argument: the device name, plus --project <slug> (repeatable)")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	req := api.AddDeviceRequest{Name: positional[0], Kind: *kind, Profile: *profile, Projects: projects}
	if *tenant != "" || *user != "" {
		req.Scope = &api.DeviceScope{User: *user, Profile: *tenant}
	}

	res, err := c.Client.AddDevice(ctx, req)
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	return c.Print(res, func() string {
		var b strings.Builder

		if res.Device.Kind == "client" {
			clikit.WriteLinef(&b, "client device %s added\n", res.Device.Name)

			if sc := res.Device.Scope; sc != nil {
				clikit.WriteLinef(&b, "bound to: %s/%s (a request for another profile is refused)\n", sc.User, sc.Profile)
			}

			clikit.WriteLinef(&b, "token:  %s\n", res.Token)
			b.WriteString("Send it as Authorization: Bearer <token> to the remote listener, never in a URL.\n")
			b.WriteString("The token is shown once; the hub keeps only its hash. Store it in the shell's keychain now.\n")

			return b.String()
		}

		clikit.WriteLinef(&b, "device %s added (profile %s, projects %s)\n", res.Device.Name, res.Device.Profile, strings.Join(res.Device.Projects, ", "))
		clikit.WriteLinef(&b, "WebDAV: %s\nuser:   %s\ntoken:  %s\n", res.WebDAV, res.Device.Name, res.Token)
		b.WriteString("The token is shown once; the hub keeps only its hash. Type it into the reader now.\n")

		return b.String()
	})
}

func (c *cli) deviceRevoke(args []string) error {
	if len(args) != 1 {
		return clikit.Usage("device revoke takes one argument: the device name")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	if err := c.Client.RevokeDevice(ctx, args[0]); err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	return c.Print(map[string]string{"revoked": args[0]}, func() string { return "revoked " + args[0] + "\n" })
}

func (c *cli) deviceList() error {
	ctx, cancel := c.Ctx()
	defer cancel()

	devices, err := c.Client.Devices(ctx)
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	if devices == nil {
		devices = []api.Device{}
	}

	return c.Print(devices, func() string {
		if len(devices) == 0 {
			return "no devices: agentink-cli device add <name> --project <slug>\n"
		}

		var b strings.Builder

		for _, d := range devices {
			state := "active"
			if d.RevokedAt != nil {
				state = "revoked"
			}

			kind := d.Kind
			if kind == "" {
				kind = "reader"
			}

			bound := ""
			if d.Scope != nil {
				bound = " " + d.Scope.User + "/" + d.Scope.Profile
			}

			clikit.WriteLinef(&b, "%-16s %-8s %-16s %-8s %s%s\n", d.Name, kind, d.Profile, state, strings.Join(d.Projects, ","), bound)
		}

		return b.String()
	})
}
