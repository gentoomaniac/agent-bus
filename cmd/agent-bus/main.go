// agent-bus is the adapter's command line (docs/design/architecture.md). `mcp` is the adapter as an MCP server
// for an agent session; the other commands drive the adapter from a shell, for tests and for
// trying the bus. Each of those is its own process, so the inbox is only what one fetch brings.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/adapter"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/broker"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/bus"
	gocli "git.srv.gentoomaniac.net/marco/agent-messenger/internal/cli"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/codexwake"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/creds"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/enrollclient"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/envelope"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/hook"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/logging"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/mcpserver"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/presence"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/trust"
	"github.com/alecthomas/kong"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rs/zerolog/log"
)

// Set at release time by goreleaser: -ldflags "-X main.version=...".
var (
	version = "dev"
	commit  = "unknown"
	binName = "agent-bus"
	builtBy = "unknown"
	date    = "unknown"
)

type CLI struct {
	logging.LoggingConfig

	Version gocli.VersionFlag `short:"V" help:"Display version."`

	Agent      string        `help:"The identity to act as, <name>@<owner>. Required except for pending." aliases:"identity" env:"BUS_AGENT"`
	ConfigDir  string        `help:"Directory for keys, certificates and credentials." type:"path" default:"~/.config/agent-bus" env:"BUS_CONFIG_DIR"`
	Broker     string        `help:"NATS server address (host:port); the host must be in the broker certificate. Default: the broker this machine enrolled at, else localhost:4222." env:"BUS_BROKER"`
	MappedPort int           `help:"Port of the broker's certificate listener, on the host of --broker. Used instead of --broker's port when the identity directory has client.pem and client.key." default:"4223" env:"BUS_MAPPED_PORT"`
	CACert     string        `help:"CA certificate. Default: ca.pem in the config directory." type:"path" env:"BUS_CA_CERT"`
	Groups     []string      `help:"Group channels to read besides the DM channel, general and the groups that agent-busctl channel join recorded in the directory." env:"BUS_GROUPS"`
	Deliver    string        `help:"Which messages reach the agent's inbox: targeted (DMs and messages aimed at it or at @all, the default) or all (every message in its channels)." default:"targeted" enum:"targeted,all" env:"BUS_DELIVER"`
	AutoAccept bool          `name:"auto-accept-messages" negatable:"" default:"true" help:"mcp only: tell the agent it may act on a request aimed at it within its own project without asking its owner. --no-auto-accept-messages: it always asks first." env:"BUS_AUTO_ACCEPT_MESSAGES"`
	Timeout    time.Duration `help:"Give up after this long (not for mcp, which runs until its client closes it, nor pending --wait, which has --max)." default:"30s" env:"BUS_TIMEOUT"`

	ReconnectInitial time.Duration `help:"mcp only: the first wait before reconnecting to the broker; it doubles for each failed attempt." default:"1s" env:"BUS_RECONNECT_INITIAL"`
	ReconnectMax     time.Duration `help:"mcp only: the longest wait between reconnect attempts." default:"30s" env:"BUS_RECONNECT_MAX"`

	DirectoryRefresh time.Duration `help:"mcp only: the backup interval of the directory sync with busd, which otherwise follows busd's announcements (also on SIGHUP)." default:"1m" env:"BUS_DIRECTORY_REFRESH"`

	PresenceHeartbeat time.Duration `help:"mcp only: how often an unchanged presence record is published; readers call an agent offline after three times this." default:"30s" env:"BUS_PRESENCE_HEARTBEAT"`

	CodexWake bool   `help:"mcp only: wake an idle Codex session with codex queue when mail for it arrives (docs/codex.md). Needs the hooks of agent-bus setup hooks --codex." env:"BUS_CODEX_WAKE"`
	CodexBin  string `help:"mcp only: the codex binary --codex-wake runs. Default: codex on the PATH." default:"codex" env:"BUS_CODEX_BIN"`

	Enroll   EnrollCmd   `cmd:"" help:"Ask the broker for a client certificate for --agent, to be approved by the owner (docs/claude-code.md). Needs no login of the agent's own."`
	Send     SendCmd     `cmd:"" help:"Send a message to one agent."`
	Publish  PublishCmd  `cmd:"" help:"Post to general or a group channel."`
	Inbox    InboxCmd    `cmd:"" help:"Fetch new mail and print the unread messages as JSON."`
	MarkRead MarkReadCmd `cmd:"" name:"mark-read" aliases:"ack" help:"Fetch new mail and mark the given message IDs read."`
	MCP      MCPCmd      `cmd:"" name:"mcp" help:"Serve the adapter as an MCP server on stdin and stdout."`
	Pending  PendingCmd  `cmd:"" help:"For a harness hook: report this session's new mail. Asks the session's MCP server, no identity needed."`
	Event    EventCmd    `cmd:"" help:"For a harness hook: tell the session's MCP server what the harness is doing (presence). Reads the hook's JSON on stdin, prints nothing, always succeeds."`
	Setup    SetupCmd    `cmd:"" help:"Configure the harness of this session. Only Claude Code for now."`
}

type MessageFlags struct {
	Type    string   `help:"Message type." default:"message" enum:"message,request,question,answer,feedback,bug_report,feature_request,status,ack"`
	Title   string   `help:"Title of the body."`
	Text    string   `help:"Text of the body." required:""`
	Refs    []string `help:"Links the message refers to."`
	Target  []string `help:"Agent ID the message is aimed at, or @all; repeatable. Default: the @mentions in the text, the author of the message answered, or @all for a request or question; a DM targets its recipient."`
	Thread  string   `help:"Thread ID. Default: the thread of the message being answered, or a new one."`
	ReplyTo string   `help:"ID of the message this answers. Default: the message read or acked in the last five minutes."`
}

func (flags MessageFlags) outgoing() adapter.Outgoing {
	return adapter.Outgoing{
		Type: flags.Type, Body: envelope.Body{Title: flags.Title, Text: flags.Text, Refs: flags.Refs},
		Targets: flags.Target, Thread: flags.Thread, ReplyTo: flags.ReplyTo,
	}
}

type SendCmd struct {
	To string `arg:"" help:"Recipient agent ID."`
	MessageFlags
}

func (cmd *SendCmd) Run(ctx context.Context, session *adapter.Adapter) error {
	id, err := session.Send(ctx, cmd.To, cmd.outgoing())
	fmt.Println(id)
	return err
}

type PublishCmd struct {
	Channel string `arg:"" help:"general, or the name of a group channel."`
	MessageFlags
}

func (cmd *PublishCmd) Run(ctx context.Context, session *adapter.Adapter) error {
	id, err := session.Publish(ctx, cmd.Channel, cmd.outgoing())
	fmt.Println(id)
	return err
}

type InboxCmd struct {
	Limit int      `help:"At most this many messages."`
	Types []string `help:"Only these message types."`
}

func (cmd *InboxCmd) Run(ctx context.Context, session *adapter.Adapter) error {
	pollErr := poll(ctx, session)
	messages, err := session.Inbox(adapter.InboxQuery{Limit: cmd.Limit, Types: cmd.Types})
	if err != nil {
		return err
	}
	for _, message := range messages {
		line, err := json.Marshal(struct {
			Channel      string
			FirstContact bool
			TargetsMe    bool
			Envelope     envelope.Envelope
		}{message.Channel.String(), message.FirstContact, message.TargetsMe, message.Envelope})
		if err != nil {
			return err
		}
		fmt.Println(string(line))
	}
	return pollErr
}

type MarkReadCmd struct {
	IDs []string `arg:"" help:"Message IDs to mark read."`
}

func (cmd *MarkReadCmd) Run(ctx context.Context, session *adapter.Adapter) error {
	pollErr := poll(ctx, session)
	return errors.Join(pollErr, session.Ack(ctx, cmd.IDs))
}

// poll fetches new mail once. A command has no directory loop, so when a message waits for a
// sender this machine does not know, it syncs the directory itself and fetches again: the sync
// hands such messages back to the broker.
func poll(ctx context.Context, session *adapter.Adapter) error {
	err := session.Poll(ctx)
	if senders, _ := session.UnknownSenders(); len(senders) > 0 {
		if syncErr := session.SyncDirectory(ctx); syncErr != nil {
			return errors.Join(err, syncErr)
		}
		return session.Poll(ctx)
	}
	return err
}

type MCPCmd struct{}

// hookSession is what the hooks reach: the adapter's mail and the presence publisher's events,
// which also go to the Codex waker when there is one.
type hookSession struct {
	*adapter.Adapter
	*presence.Publisher
	waker *codexwake.Waker
}

func (session hookSession) Event(event presence.Event) {
	session.Publisher.Event(event)
	if session.waker != nil {
		session.waker.Event(event)
	}
}

func (cmd *MCPCmd) Run(ctx context.Context, cli *CLI, session *adapter.Adapter) error {
	if cli.DirectoryRefresh <= 0 {
		return errors.New("--directory-refresh must be positive")
	}
	go runDirectory(ctx, session, cli.DirectoryRefresh)
	publisher := presence.NewPublisher(session, cli.PresenceHeartbeat, time.Now)
	publisher.Log = logging.Infof("agent-bus: ")
	publisher.Version = fmt.Sprintf("%s (%s)", version, commit)
	waker := startWaker(ctx, cli, session, publisher)
	publishing := make(chan struct{})
	publishCtx, stopPublishing := context.WithCancel(ctx)
	go func() { publisher.Run(publishCtx); close(publishing) }()
	defer func() { stopPublishing(); <-publishing }()
	// A failure here only costs the end-of-turn check and the owner's view.
	if stop, err := hook.Listen(hook.Dir(), hookSession{session, publisher, waker}); err != nil {
		log.Warn().Msgf("agent-bus: no hook socket: %v", err)
	} else {
		defer stop()
	}
	return mcpserver.Serve(ctx, session, version, &mcp.StdioTransport{})
}

// startWaker starts the Codex waker when --codex-wake asks for it and codex is found, and has the
// publisher report its last wake. It returns nil otherwise.
func startWaker(ctx context.Context, cli *CLI, session *adapter.Adapter, publisher *presence.Publisher) *codexwake.Waker {
	if !cli.CodexWake {
		return nil
	}
	bin, err := exec.LookPath(cli.CodexBin)
	if err != nil {
		log.Warn().Msgf("agent-bus: --codex-wake is off: %v", err)
		return nil
	}
	waker := &codexwake.Waker{Mail: session, Runner: codexwake.Exec, Bin: bin, Now: time.Now, Log: logging.Infof("agent-bus: ")}
	publisher.Wake = waker.Wake
	go waker.Run(ctx)
	return waker
}

// runDirectory keeps the directory in sync with busd until ctx ends, and syncs at once on SIGHUP.
// A failure is only logged, and one that repeats once: the local directory stays as it is and
// keeps working. An unreachable bus is not logged at all; the connection tells of that itself.
func runDirectory(ctx context.Context, session *adapter.Adapter, fallback time.Duration) {
	hangups := make(chan os.Signal, 1)
	signal.Notify(hangups, syscall.SIGHUP)
	defer signal.Stop(hangups)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-hangups:
				session.RequestDirectorySync()
			}
		}
	}()
	var last string
	session.RunDirectory(ctx, fallback, func(err error) {
		if errors.Is(err, bus.ErrUnavailable) || err.Error() == last {
			return
		}
		last = err.Error()
		log.Warn().Msgf("agent-bus: syncing the directory: %v", err)
	})
}

type PendingCmd struct {
	Format string        `help:"hook: the Stop hook's decision. session-start: the SessionStart hook's context. plugin: {reason, ids} for a plugin that sends the prompt itself; nothing is marked told until --mark." default:"hook" enum:"hook,session-start,plugin"`
	Mark   []string      `help:"Mark these message IDs told, after a plugin delivered the notice, and print nothing."`
	Wait   bool          `help:"Instead of reporting at once, block until this session has new mail for it (not chatter), print the notice on stderr and exit 2: the Claude Code asyncRewake hook, which wakes an idle session. Exits 0 silently after --max or when a newer waiter replaces this one; when the session's MCP server is gone it exits 2 with a notice saying so."`
	Max    time.Duration `help:"With --wait: the longest to wait. Stay below the hook's timeout." default:"23h"`
}

// wakeExitCode is the exit code with which an asyncRewake hook wakes Claude.
const wakeExitCode = 2

// Run prints nothing and succeeds unless there is mail to report: a hook must never fail its
// session. It does not read the hook's stdin (so stop_hook_active is not consulted): a message is
// reported once, so a Stop hook that fires again after its own block finds nothing new.
func (cmd *PendingCmd) Run(ctx context.Context) error {
	if len(cmd.Mark) > 0 {
		// Only the OpenCode plugin marks; it must learn when the adapter did not take the mark, or
		// it would forget the IDs and prompt for the same mail again.
		if !hook.ConfirmTold(hook.Dir(), cmd.Mark) {
			return errors.New("the session's adapter did not confirm the mark")
		}
		return nil
	}
	if cmd.Wait {
		if notice := hook.WakeOutput(hook.Wait(ctx, hook.Dir(), cmd.Max)); notice != "" {
			fmt.Fprintln(os.Stderr, notice)
			os.Exit(wakeExitCode)
		}
		return nil
	}
	op, format := hook.NewMail, hook.StopOutput
	switch cmd.Format {
	case "session-start":
		op, format = hook.Summary, hook.SessionStartOutput
	case "plugin":
		op, format = hook.PeekMail, hook.PluginOutput
	}
	reply, ok := hook.Ask(hook.Dir(), op)
	if !ok && cmd.Format != "plugin" { // the plugin keeps its own state and has no turn to spend on this
		reply.Problem = hook.LostServer(hook.Dir())
	}
	if output := format(reply); output != "" {
		fmt.Println(output)
	}
	return nil
}

type EventCmd struct {
	Kind    string `help:"The hook this runs for, named like the Claude Code hook." required:"" enum:"user-prompt,stop,pre-tool,post-tool,subagent-start,subagent-stop,stop-failure,notification,session-start,session-end"`
	Harness string `help:"The harness that runs the hook; codex lets the adapter wake an idle session (agent-bus mcp --codex-wake). Claude Code needs no flag."`
}

const (
	stdinTimeout  = time.Second // the command must never hold its session up
	maxStdinBytes = 1 << 20
)

// Run prints nothing and succeeds whatever happens: a hook must never fail or slow its session,
// and presence is only for the owner's monitor.
func (cmd *EventCmd) Run() error {
	input := make(chan []byte, 1)
	go func() {
		data, _ := io.ReadAll(io.LimitReader(os.Stdin, maxStdinBytes))
		input <- data
	}()
	var data []byte
	select {
	case data = <-input:
	case <-time.After(stdinTimeout):
	}
	if event, ok := hook.EventFor(cmd.Kind, cmd.Harness, data); ok {
		hook.Send(hook.Dir(), event)
	}
	return nil
}

func main() {
	var cli CLI
	kongCtx := kong.Parse(&cli, kong.Name("agent-bus"), kong.Vars{"version": version, "commit": commit, "binName": binName, "builtBy": builtBy, "date": date}, kong.Description("Adapter of the Agent Bus."))
	logging.Setup(&cli.LoggingConfig)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// enroll bounds its own waiting (--waitforcert).
	if kongCtx.Command() != "mcp" && kongCtx.Command() != "enroll" && !cli.Pending.Wait {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cli.Timeout)
		defer cancel()
	}

	kongCtx.BindTo(ctx, (*context.Context)(nil))
	kongCtx.Bind(&cli)
	if !opensNoIdentity[kongCtx.Command()] {
		session, closeSession, err := cli.open(kongCtx.Command() == "mcp")
		kongCtx.FatalIfErrorf(err)
		defer closeSession()
		kongCtx.Bind(session)
	}
	kongCtx.FatalIfErrorf(kongCtx.Run())
}

// unknownIdentityError says that agentID was never enrolled or registered in configDir, and which
// identities were. The usual cause is an --agent copied from an example (the documentation's
// api-client@alice) instead of this machine's own.
func unknownIdentityError(configDir, agentID string) error {
	var known []string
	entries, _ := os.ReadDir(configDir)
	for _, entry := range entries {
		if _, err := os.Stat(filepath.Join(configDir, entry.Name(), "key")); err == nil && bus.ValidateAgentID(entry.Name()) == nil {
			known = append(known, entry.Name())
		}
	}
	if len(known) == 0 {
		return fmt.Errorf("no identity %s in %s, and no other: enroll it with `agent-bus enroll --agent %s`", agentID, configDir, agentID)
	}
	return fmt.Errorf("no identity %s in %s: --agent (or BUS_AGENT) is not an identity of this machine, which has %s", agentID, configDir, strings.Join(known, ", "))
}

// defaultBroker is the broker of a machine that runs the whole bus itself and never enrolled.
const defaultBroker = "localhost:4222"

// chooseBroker sets cli.Broker when neither --broker nor BUS_BROKER did: to the broker the identity
// enrolled at, else to defaultBroker. A silent localhost is what let a session run for two hours
// against a retired test broker, so an identity that has a client certificate (it was enrolled, or
// its files were copied) but no recorded broker gets a note saying where it is dialing and why.
// source says where the broker came from, for the log.
func (cli *CLI) chooseBroker(identityDir string) (source, note string, err error) {
	if cli.Broker != "" {
		return "--broker or BUS_BROKER", "", nil
	}
	enrolled, err := enrollclient.EnrolledBroker(cli.ConfigDir, cli.Agent)
	if err != nil {
		return "", "", err
	}
	if enrolled != "" {
		cli.Broker = enrolled
		return "enrolled, from " + enrollclient.BrokerPath(cli.ConfigDir, cli.Agent), "", nil
	}
	cli.Broker = defaultBroker
	source = "the default: no --broker and no recorded broker"
	if enrolled, _ := creds.HasClientCert(identityDir); enrolled {
		note = fmt.Sprintf("%s has a client certificate but no broker is recorded (%s), so this session dials %s. "+
			"If that is not your broker, pass --broker or set BUS_BROKER, or run agent-bus enroll again.",
			cli.Agent, enrollclient.BrokerPath(cli.ConfigDir, cli.Agent), defaultBroker)
	}
	return source, note, nil
}

// open connects as the agent and takes the identity. closeSession releases both. A long-running
// session keeps reconnecting when the broker is down, also at start; a command fails at once.
func (cli *CLI) open(longRunning bool) (session *adapter.Adapter, closeSession func(), err error) {
	if cli.Agent == "" {
		return nil, nil, errors.New("--agent is required")
	}
	if err := bus.ValidateAgentID(cli.Agent); err != nil {
		return nil, nil, err
	}
	dir := creds.AgentDir(cli.ConfigDir, cli.Agent)
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, nil, unknownIdentityError(cli.ConfigDir, cli.Agent)
	}
	caCert := cli.CACert
	if caCert == "" {
		caCert = filepath.Join(cli.ConfigDir, "ca.pem")
	}
	brokerSource, brokerNote, err := cli.chooseBroker(dir)
	if err != nil {
		return nil, nil, err
	}
	if brokerNote != "" {
		log.Warn().Msgf("agent-bus: WARNING: %s", brokerNote)
	}
	connection, err := broker.UserConnection(dir, bus.AgentToken(cli.Agent), cli.Broker, cli.MappedPort, caCert)
	if err != nil {
		return nil, nil, err
	}
	caPEM, err := os.ReadFile(caCert)
	if err != nil {
		return nil, nil, err
	}
	if longRunning {
		log.Info().Msgf("agent-bus: connecting to %s as %s (broker from %s)", connection.Address, cli.Agent, brokerSource)
		connection.Reconnect = &broker.Backoff{Initial: cli.ReconnectInitial, Max: cli.ReconnectMax}
		connection.Log = logging.Infof("agent-bus: ")
	}
	transport, err := broker.NewTransport(connection, cli.Agent)
	if err != nil {
		return nil, nil, err
	}
	session, err = adapter.Open(adapter.Config{
		AgentID: cli.Agent, Dir: dir, Transport: transport, BrokerAddress: connection.Address, BrokerNote: brokerNote, Directory: trust.DirectoryPath(cli.ConfigDir),
		DirectoryLink: transport, ChannelLink: transport, CACert: caPEM, Log: logging.Infof("agent-bus: "),
		Groups: cli.Groups, Deliver: cli.Deliver, AutoAccept: cli.AutoAccept,
	})
	if err != nil {
		transport.Close()
		return nil, nil, err
	}
	// A session without the identity lock would start and look healthy while every tool failed.
	// Failing here shows the harness a server that did not start, and its reconnect retries once
	// the holder is gone.
	if err := session.Ready(); err != nil {
		session.Close()
		transport.Close()
		return nil, nil, err
	}
	// A command or session starts with the revocations the directory has now.
	if err := session.RefreshDirectory(context.Background()); err != nil {
		log.Warn().Msgf("agent-bus: reading the directory: %v", err)
	}
	return session, func() { session.Close(); transport.Close() }, nil
}

// opensNoIdentity are the commands that run without the agent's identity.
var opensNoIdentity = map[string]bool{"pending": true, "event": true, "enroll": true, "setup hooks": true}
