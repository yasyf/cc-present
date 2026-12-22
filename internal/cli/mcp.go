package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"

	"github.com/spf13/cobra"

	"github.com/yasyf/cc-interact/channel"
	"github.com/yasyf/cc-interact/cmd"
	"github.com/yasyf/cc-interact/delivery"
	"github.com/yasyf/cc-interact/event"
	"github.com/yasyf/cc-interact/mcpstdio"

	"github.com/yasyf/cc-present/internal/app"
	ccdaemon "github.com/yasyf/cc-present/internal/daemon"
	"github.com/yasyf/cc-present/internal/mcpapp"
	"github.com/yasyf/cc-present/internal/packs"
	"github.com/yasyf/cc-present/internal/web"
)

const mcpConsumerName = "cursor-mcp"

type mcpHTMLRenderer struct {
	openClient   func(ctx context.Context) (*ccdaemon.Client, error)
	defaultSess  string
	defaultScope string
	defaultPID   int
	dist         fs.FS
	packConfig   func() ([]string, []string)
}

func (m *mcpHTMLRenderer) loadPacks(ctx context.Context, scope string) *packs.Registry {
	var devDirs, disabled []string
	if m.packConfig != nil {
		devDirs, disabled = m.packConfig()
	} else if cfg, err := app.ReadConfig(); err == nil {
		devDirs, disabled = cfg.PackDirs, cfg.DisabledPacks
	}
	merged := slices.Clone(devDirs)
	for _, wsDir := range packs.WorkspacePackDirs(scope) {
		if !slices.Contains(merged, wsDir) {
			merged = append(merged, wsDir)
		}
	}
	return packs.Load(ctx, merged, disabled)
}

func (m *mcpHTMLRenderer) renderBoardHTML(ctx context.Context, subjectID string) (string, error) {
	dist := m.dist
	if dist == nil {
		dist = web.Dist()
	}
	bootstrap := mcpapp.BootstrapData{
		SubjectID: subjectID,
	}
	if cl, err := m.openClient(ctx); err == nil {
		defer func() { _ = cl.CloseSession() }()
		ref := subjectID
		if ref == ccdaemon.MCPActiveSubject || ref == "current" {
			ref = ""
		}
		if snap, err := cl.Snapshot(ctx, m.defaultSess, m.defaultScope, m.defaultPID, ref); err == nil {
			bootstrap.SubjectID = snap.SubjectID
			bootstrap.Slug = snap.Slug
			bootstrap.URL = snap.URL
			if raw, err := json.Marshal(struct {
				Seq      int64           `json:"seq"`
				Revision int             `json:"revision"`
				State    json.RawMessage `json:"state"`
			}{Seq: snap.Seq, Revision: snap.Revision, State: snap.State}); err == nil {
				bootstrap.InitialSnapshot = raw
			}
		} else if subjectID == ccdaemon.MCPActiveSubject || subjectID == "current" {
			bootstrap.SubjectID = ""
		}
	}
	embeddedPacks, err := mcpapp.CollectPacks(m.loadPacks(ctx, m.defaultScope))
	if err != nil {
		return "", fmt.Errorf("collect mcp app packs: %w", err)
	}
	bootstrap.Packs = embeddedPacks
	return mcpapp.RenderHTML(dist, bootstrap)
}

func buildMCPBridge(ctx context.Context, d cmd.Deps, opts mcpBridgeOpts) (*mcpstdio.Bridge, error) {
	scope := resolveScope(opts.cwd)
	pid := 0
	if d.ClaudePID != nil {
		pid = d.ClaudePID()
	}
	sess := resolveSession(ctx, opts.session, scope, pid)

	openClient := func(ctx context.Context) (*ccdaemon.Client, error) {
		if d.EnsureCurrent != nil {
			if err := d.EnsureCurrent(ctx); err != nil {
				return nil, err
			}
		}
		return client(ctx, d)
	}

	toolRT := ccdaemon.NewToolRuntime(ccdaemon.ToolRuntimeConfig{
		OpenClient:     openClient,
		DefaultSession: sess,
		DefaultScope:   scope,
		DefaultPID:     pid,
		ResolveScope:   resolveScope,
	})
	mcpAppSink := toolRT.MCPAppSink()

	renderer := &mcpHTMLRenderer{
		openClient:   openClient,
		defaultSess:  sess,
		defaultScope: scope,
		defaultPID:   pid,
		dist:         opts.dist,
		packConfig:   opts.packConfig,
	}

	var sink delivery.DeliverySink = mcpAppSink
	if !opts.noCloudSteer {
		cloudSink, err := maybeCloudSteerSink(ctx, opts.cloudSteer)
		if err != nil {
			slog.Warn("cursor cloud steer sink unavailable; continuing with mcp-app sink only", "err", err)
		} else if cloudSink != nil {
			sink = delivery.NewMultiSink(mcpAppSink, cloudSink)
		}
	}

	caller := mcpstdio.NewDaemonCaller(mcpstdio.CallerConfig{
		NewClient:     d.NewClient,
		EnsureCurrent: d.EnsureCurrent,
		Session:       sess,
		Scope:         scope,
		PID:           pid,
	})
	readResource := mcpAppSink.ReadResource(renderer.renderBoardHTML)
	bridge, err := mcpstdio.NewBridge(ctx, mcpstdio.Config{
		Name:         "cc-present",
		Version:      d.Version,
		Instructions: ccdaemon.MCPServerNotesText,
		Session:      sess,
		Scope:        scope,
		PID:          pid,
		Paths:        d.Paths,
		Consumer:     mcpConsumerName,
		Caller:       caller,
		Tools:        toolRT.Tools(),
		Resources: []channel.Resource{
			{
				URI:         ccdaemon.MCPActiveURI,
				Name:        "Active cc-present board",
				Description: "Self-contained interactive board for the active cc-present session.",
				MimeType:    channel.MCPAppMIMEType,
				Read:        readResource,
			},
		},
		ResourceTemplates: []channel.ResourceTemplate{
			mcpAppSink.ResourceTemplate(),
		},
		ReadResource:  readResource,
		Sink:          sink,
		ExcludeOrigin: event.OriginAgent,
		ResumesLive:   d.ChannelResumesLive,
		WindowAlive:   d.WindowAlive,
	})
	if err != nil {
		return nil, err
	}
	mcpAppSink.SetNotifier(bridge.Server())
	return bridge, nil
}

type mcpBridgeOpts struct {
	session      string
	cwd          string
	noCloudSteer bool
	cloudSteer   delivery.CursorCloudSteerConfig
	dist         fs.FS
	packConfig   func() ([]string, []string)
}

func newMCPCmd(d cmd.Deps) *cobra.Command {
	var opts mcpBridgeOpts
	c := &cobra.Command{
		Use:   "mcp",
		Short: "Run the Cursor-compatible stdio MCP server with inline MCP App UI",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			bridge, err := buildMCPBridge(c.Context(), d, opts)
			if err != nil {
				return err
			}
			return bridge.Serve(c.Context(), c.InOrStdin(), c.OutOrStdout())
		},
	}
	c.Flags().StringVar(&opts.session, "session", "", "session id (defaults to $CC_PRESENT_SESSION_ID, $PI_SESSION_ID, $CLAUDE_CODE_SESSION_ID, $GROK_SESSION_ID, $CURSOR_AGENT_SOCKET, or workspace)")
	c.Flags().StringVar(&opts.cwd, "cwd", "", "working directory (defaults to $CURSOR_PROJECT_DIR, $CLAUDE_PROJECT_DIR, or current directory)")
	c.Flags().BoolVar(&opts.noCloudSteer, "no-cloud-steer", false, "disable automatic CursorCloudSteerSink when running on a Cursor Cloud Agent")
	c.Flags().StringVar(&opts.cloudSteer.AgentID, "cloud-agent-id", "", "override Cursor Cloud Agent bcId for steer delivery")
	c.Flags().StringVar(&opts.cloudSteer.SocketPath, "cloud-socket", "", "override Cursor agent metadata socket path")
	c.Flags().StringVar(&opts.cloudSteer.APIKey, "cloud-api-key", "", "override Cursor Cloud API key")
	c.Flags().StringVar(&opts.cloudSteer.BaseURL, "cloud-base-url", "", "override Cursor Cloud API base URL")
	return c
}
