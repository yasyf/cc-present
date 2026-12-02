// Package cli builds the cobra command tree: cc-present's artifact commands
// (start, push, update-block, remove-block, reply, round, revising, outcomes,
// close) layered on cc-interact's reusable substrate commands (daemon, watch,
// status, stop, session-record, channel-ack, channel, and the hidden agent-plane
// hook handlers).
package cli

import (
	"github.com/spf13/cobra"

	"github.com/yasyf/cc-interact/cmd"

	"github.com/yasyf/cc-present/internal/app"
	"github.com/yasyf/cc-present/internal/version"
)

// NewRootCmd builds the root command and registers its subcommands.
func NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "cc-present",
		Short:         "Approval boards where every click streams back to the agent.",
		Version:       version.String(),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetVersionTemplate("{{.Version}}\n")
	d := app.Deps()
	root.AddCommand(
		// Substrate commands from cc-interact.
		cmd.DaemonCmd(d),
		requireSession(d, cmd.WatchCmd(d)),
		cmd.StatusCmd(d),
		cmd.StopCmd(d),
		cmd.SessionRecordCmd(d),
		cmd.ChannelAckCmd(d),
		cmd.ChannelCmd(d),
		cmd.ChannelCheckCmd(d),
		// Substrate agent-plane hook handlers (hidden).
		cmd.AgentStartCmd(d),
		cmd.AgentInjectCmd(d),
		cmd.AgentStopCmd(d),
		cmd.AgentReportCmd(d),
		// cc-present artifact commands.
		newMCPCmd(d),
		newSteerCmd(d),
		newStartCmd(d),
		newShowCmd(d),
		newPushCmd(d),
		newUpdateBlockCmd(d),
		newRemoveBlockCmd(d),
		newMoveBlockCmd(d),
		newReplyCmd(d),
		newVerdictCmd(d),
		newAskCmd(d),
		newSendCmd(d),
		newSlackSyncCmd(d),
		newRoundCmd(d),
		newRevisingCmd(d),
		newOutcomesCmd(d),
		newBlockCmd(d),
		newCloseCmd(d),
		newSessionsCmd(d),
		newVersionCmd(),
		// Host network access: LAN pairing and synckit mesh trust.
		newPairCmd(d),
		newTrustCmd(d),
		newPackCmd(),
	)
	root.AddCommand(platformCmds()...)
	return root
}
