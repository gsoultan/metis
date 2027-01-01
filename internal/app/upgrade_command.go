package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/sigstore/sigstore-go/pkg/root"

	"github.com/gsoultan/metis/internal/pkg/distribution"
	"github.com/gsoultan/metis/internal/pkg/selfupgrade"
	"github.com/gsoultan/metis/server/domains/services/contracts"
	serviceimpl "github.com/gsoultan/metis/server/domains/services/impl"
)

const upgradeStartTimeout = 5 * time.Minute

// upgradeMigrateTimeout bounds the new release's first start while it is
// visibly migrating. It stays under the upgrade unit's TimeoutStartSec of 2h,
// with room for the downloads and the backup before it and a rollback after.
const upgradeMigrateTimeout = 75 * time.Minute

// upgradeRequestFile is where the Upgrades page leaves a request, in the
// service's own state directory; the package's <name>-upgrade.path watches
// it. The package's own paths are in deploy/linux and .goreleaser.yaml.
func upgradeRequestFile(d distribution.Distribution) string {
	return d.StateDir() + "/upgrade-request.json"
}

// upgradeStatusFile is where the helper reports progress.
func upgradeStatusFile(d distribution.Distribution) string {
	return d.StateDir() + "/upgrade/status.json"
}

// runUpgradeCommand is `metis upgrade --to vX.Y.Z`: install a newer release
// on a host where a Linux package installed this one. It runs as root, beside
// the service and never inside it, and refuses anything it cannot verify.
func (a *App) runUpgradeCommand(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	flags.SetOutput(out)
	to := flags.String("to", "", "the release to install, such as v0.8.0")
	allowDowngrade := flags.Bool("allow-downgrade", false, "install an older release than the one running")
	requestedBy := flags.String("requested-by", "", "who asked for the upgrade, kept in its status")
	envFile := flags.String("env-file", a.distribution.EnvFile(), "the service's environment file")
	stateDir := flags.String("state-dir", a.distribution.StateDir(), "the service's working directory")
	fromRequest := flags.String("from-request", "", "take the release and requester from the Upgrades page's request file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *fromRequest != "" {
		if *to != "" || *allowDowngrade {
			return errors.New("--from-request takes the release from the request; it is not combined with --to or --allow-downgrade")
		}
		request, err := selfupgrade.TakeRequest(*fromRequest)
		if err != nil {
			return err
		}
		*to, *requestedBy = request.To, request.RequestedBy
	}
	if *to == "" {
		return fmt.Errorf("say which release to install: %s upgrade --to vX.Y.Z (the Upgrades page names the newest)", a.distribution.Name)
	}
	if os.Geteuid() != 0 {
		return fmt.Errorf("an upgrade installs a package and restarts the service, so it runs as root: sudo %s upgrade --to %s", a.distribution.Name, *to)
	}
	if install := serviceimpl.DetectInstall(a.distribution); install != contracts.InstallPackage {
		return fmt.Errorf("this metis was not installed from a Linux package (%s), so it is upgraded the way it was installed; see docs/upgrading.md", install)
	}

	gid := 0
	if group, err := user.LookupGroup(a.distribution.Name); err == nil {
		// A group id that is not a number leaves the status root's alone.
		if n, err := strconv.Atoi(group.Gid); err == nil {
			gid = n
		}
	}
	plan, err := a.upgradePlan(ctx, *to, *envFile, *stateDir)
	if err != nil {
		if *fromRequest != "" {
			refusal := selfupgrade.Status{To: *to, RequestedBy: *requestedBy, Step: "prepare", Detail: err.Error()}
			if writeErr := selfupgrade.RecordRefusal(filepath.Join(*stateDir, "upgrade"), gid, refusal); writeErr != nil {
				log.Warn().Err(writeErr).Msg("The Upgrades page will not show why this upgrade was refused")
			}
		}
		return err
	}
	plan.AllowDowngrade = *allowDowngrade
	plan.StatusGID = gid
	plan.RequestedBy = strings.TrimSpace(*requestedBy)
	if plan.RequestedBy == "" {
		plan.RequestedBy = os.Getenv("SUDO_USER")
	}

	say := func(format string, args ...any) {
		// The terminal may be gone, as under systemd; status.json has it all.
		if _, err := fmt.Fprintf(out, format, args...); err != nil {
			log.Debug().Err(err).Msg("upgrade: could not write to its output")
		}
	}
	say("Upgrading to %s. Progress is kept in %s.\n", *to, filepath.Join(plan.Dir, "status.json"))
	status, err := plan.Run(ctx)
	for _, step := range status.Steps {
		say("  %s  %-10s %s\n", step.At.Local().Format("15:04:05"), step.Name, step.Detail)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", status.Outcome, err)
	}
	say("Metis %s is serving. The backup taken first is %s.\n", status.To, status.Backup)
	if status.Detail != "" {
		say("%s\n", status.Detail)
	}
	return nil
}

// upgradePlan reads the installation the way its service reads it and builds
// the plan on the real host.
func (a *App) upgradePlan(ctx context.Context, to, envFile, stateDir string) (*selfupgrade.Plan, error) {
	if err := loadServiceEnvironment(envFile); err != nil {
		return nil, err
	}
	// config.yaml is read relative to the service's working directory.
	if err := os.Chdir(stateDir); err != nil {
		return nil, err
	}
	// The listen address the setup wizard saved there, as the service reads it.
	useConfigFile()
	dsn, err := a.resolveDSN()
	if err != nil {
		return nil, err
	}
	base, err := selfupgrade.ProbeBase(resolveAddress(envHTTPAddress, defaultHTTPAddress))
	if err != nil {
		return nil, err
	}
	format, err := selfupgrade.DetectFormat(selfupgrade.ExecProbe(ctx, a.distribution.Name))
	if err != nil {
		return nil, err
	}
	// Sigstore's root of trust, fetched over TUF and checked against the root
	// sigstore-go carries.
	trusted, err := root.FetchTrustedRoot()
	if err != nil {
		return nil, fmt.Errorf("fetch Sigstore's trusted root to verify the release: %w", err)
	}
	host := selfupgrade.PackageHost{Format: format, Service: a.distribution.Name}
	database := selfupgrade.Postgres{DSN: dsn}
	return &selfupgrade.Plan{
		To:             to,
		Package:        a.distribution.Name,
		Format:         format,
		GOARCH:         runtime.GOARCH,
		Dir:            filepath.Join(stateDir, "upgrade"),
		BackupDir:      filepath.Join(stateDir, "backups"),
		StartTimeout:   upgradeStartTimeout,
		MigrateTimeout: upgradeMigrateTimeout,
		// The address is a constant in this source, so the plain client; see
		// upgradeService for why not the guarded one.
		Releases: selfupgrade.GitHubReleases{
			Client: &http.Client{Timeout: 10 * time.Minute},
			Base:   a.distribution.DownloadBase(),
		},
		Verifier: selfupgrade.SignatureVerifier{
			Trusted:                trusted,
			WorkflowIdentityPrefix: a.distribution.WorkflowIdentityPrefix(),
		},
		Service:   host,
		Installer: host,
		Server:    selfupgrade.LocalServer{Client: &http.Client{Timeout: 5 * time.Second}, Base: base},
		Database:  database,
	}, nil
}

// loadServiceEnvironment sets what the service's EnvironmentFile sets, over
// anything in the caller's shell, so the upgrade reads the service's
// database and not one a stray DATABASE_URL names.
func loadServiceEnvironment(path string) error {
	raw, err := os.ReadFile(filepath.Clean(path))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	values, err := selfupgrade.ParseEnvFile(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for key, value := range values {
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}
	return nil
}
