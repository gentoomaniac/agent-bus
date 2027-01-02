import * as vscode from "vscode";
import { categorize, describeChannel } from "./channels";
import { ambiguousNames, conversationSides, isOwnDirect, otherAgent, splitDirects } from "./conversations";
import { isOffline, visibleAgents } from "./agentList";
import { bellOf } from "./notify";
import { dmAgents, groupBy, ownerOf, shortName } from "./names";
import { ago, contextLong, contextShort, describePresence, noHooksLong, recentActivity, wakeDetail, wakeWarning } from "./presence";
import { Session } from "./session";
import { shortTime } from "./time";
import { Agent, Channel, Presence } from "./types";
import { lastContactText, splitWaiting, waitingItemRow, waitingMoreText, waitingSummary } from "./waiting";

const RECENT_CHILDREN = 3; // recent activities listed under an agent
const RECENT_TOOLTIP = 10; // and in its tooltip

// A row of a view. An owner group's id is the name the monitor's prefs use for it when it is folded.
export type Node =
  | { kind: "showAll" } // the last row of Agent Conversations: reveals the conversations not active lately, or hides them again
  | { kind: "group"; id: string; label: string; children: Node[] }
  | { kind: "channel"; channel: Channel }
  | { kind: "agent"; agent: Agent }
  | { kind: "agentDetail"; id: string; label: string; description: string; icon: string; open?: { channel: string; sequence: number } }; // a worker, a recent activity or a waiting request, which opens its message

// The icon and color of an agent, by presence state. Every error:<kind> looks the same.
function stateIcon(state: string): vscode.ThemeIcon {
  const color = (id: string) => new vscode.ThemeColor(id);
  if (state === "working") return new vscode.ThemeIcon("sync", color("charts.green"));
  if (state === "idle") return new vscode.ThemeIcon("circle-filled", color("charts.blue"));
  if (state === "waiting_for_owner") return new vscode.ThemeIcon("bell", color("charts.yellow"));
  if (state === "rate_limited") return new vscode.ThemeIcon("watch", color("charts.orange"));
  if (state === "unresponsive") return new vscode.ThemeIcon("warning", color("charts.red"));
  if (state.startsWith("error:")) return new vscode.ThemeIcon("error", color("charts.red"));
  return new vscode.ThemeIcon("circle-outline", color("disabledForeground"));
}

// Agents sit in a folding group per owner, by their short names; the tooltips keep the full IDs. A
// group's id is what the monitor's prefs keep when it is folded. `agents` come in visibleAgents order.
function agentGroups(agents: Agent[]): Node[] {
  return groupBy(agents, (agent) => ownerOf(agent.id)).map(({ key, items }) => ({
    kind: "group", id: "agents@" + key, label: key || "(no owner)", children: items.map((agent): Node => ({ kind: "agent", agent })),
  }));
}

// The view sections of the Agent Bus side bar, each a view of its own (package.json "views").
export const SECTIONS = ["favourites", "channels", "dms", "agentConversations", "agents"] as const;
export type Section = (typeof SECTIONS)[number];

// One view section: its rows, and the owner groups under Agents.
export class AgentMessengerTree implements vscode.TreeDataProvider<Node> {
  private readonly emitter = new vscode.EventEmitter<void>();
  readonly onDidChangeTreeData = this.emitter.event;
  private showingAllConversations = false;
  private ambiguous = new Set<string>(); // short names of more than one known agent, as of the last change

  constructor(
    private readonly session: Session,
    private readonly section: Section,
  ) {
    session.onDidChange(() => {
      this.ambiguous = ambiguousNames(this.model.agents.map((agent) => agent.id));
      this.emitter.fire();
    });
  }

  private get model() {
    return this.session.model;
  }

  getChildren(node?: Node): Node[] {
    if (node?.kind === "agent") return this.agentChildren(node.agent);
    if (node) return node.kind === "group" ? node.children : [];
    const { channels } = this.model;
    const categories = categorize(channels, this.session.prefs.favourites);
    const channelNodes = (list: Channel[]): Node[] => list.map((channel) => ({ kind: "channel", channel }));
    if (this.section === "favourites") return channelNodes(categories.favourites);
    if (this.section === "channels") return channelNodes(categories.channels);
    if (this.section === "dms" || this.section === "agentConversations") return this.conversationNodes(categories.directMessages);
    return agentGroups(this.listedAgents().shown);
  }

  // The Agents list: the registry but the monitor's own agent, without the offline ones unless
  // the setting shows them. `hiddenOffline` is how many it left out.
  listedAgents(): { shown: Agent[]; hiddenOffline: number; hiddenWaiting: number } {
    const showOffline = vscode.workspace.getConfiguration("agentMessenger").get<boolean>("showOfflineAgents", false);
    const byId = new Map(this.model.agents.filter((agent) => agent.id !== this.model.self).map((agent) => [agent.id, agent]));
    const { shown, hiddenOffline, hiddenWaiting } = visibleAgents(
      [...byId.keys()], (id) => isOffline(this.model.presence.get(id)?.state), showOffline, (id) => !!this.model.presence.get(id)?.waiting?.count,
    );
    return { shown: shown.map((id) => byId.get(id)!), hiddenOffline, hiddenWaiting };
  }

  // The monitor's own DMs under Direct Messages; under Agent Conversations those of other agents
  // that were active within a day, or all of them after "Show all".
  private conversationNodes(directs: Channel[]): Node[] {
    const conversations = splitDirects(directs, this.model.self, Date.now());
    if (this.section === "dms") return conversations.own.map((channel): Node => ({ kind: "channel", channel }));
    const shown = (this.showingAllConversations ? conversations.agents : conversations.recentAgents).map((channel): Node => ({ kind: "channel", channel }));
    return conversations.agents.length > conversations.recentAgents.length ? [...shown, { kind: "showAll" }] : shown;
  }

  refresh(): void {
    this.emitter.fire();
  }

  toggleShowAll(): void {
    this.showingAllConversations = !this.showingAllConversations;
    this.emitter.fire();
  }

  getTreeItem(node: Node): vscode.TreeItem {
    if (node.kind === "showAll") {
      const item = new vscode.TreeItem(this.showingAllConversations ? "Show recent only" : "Show all");
      item.id = "showAllConversations";
      item.iconPath = new vscode.ThemeIcon(this.showingAllConversations ? "chevron-up" : "chevron-down");
      item.command = { command: "agentMessenger.showAllConversations", title: "Show all" };
      return item;
    }
    if (node.kind === "channel") return this.channelItem(node.channel);
    if (node.kind === "agent") return this.agentItem(node.agent);
    if (node.kind === "agentDetail") {
      const item = new vscode.TreeItem(node.label);
      item.id = node.id;
      item.description = node.description;
      item.tooltip = new vscode.MarkdownString().appendText(node.label);
      item.iconPath = new vscode.ThemeIcon(node.icon);
      if (node.open) item.command = { command: "agentMessenger.openWaiting", title: "Open Message", arguments: [node.open.channel, node.open.sequence] };
      return item;
    }
    const collapsed = this.session.prefs.collapsed.has(node.id);
    const item = new vscode.TreeItem(node.label, collapsed ? vscode.TreeItemCollapsibleState.Collapsed : vscode.TreeItemCollapsibleState.Expanded);
    item.id = "group:" + node.id;
    return item;
  }

  // Remembers an owner group the user folded or unfolded, so it stays so after a refresh or restart.
  setCollapsed(node: Node, collapsed: boolean): void {
    if (node.kind === "group") this.session.prefs.setCollapsed(node.id, collapsed);
  }

  private channelItem(channel: Channel): vscode.TreeItem {
    const item = new vscode.TreeItem(describeChannel(channel));
    const unread = this.model.unreadCount(channel.id);
    item.id = channel.id;
    const favourite = this.session.prefs.favourites.has(channel.id);
    const { prefs } = this.session;
    const subscribed = prefs.subscribed.has(channel.id);
    const ownDirect = isOwnDirect(channel, this.model.self);
    // The context value says which of the star and bell actions the menu offers, ".group" that
    // members can be invited, and ".notifying" or ".silent" what the bell of an own DM does; that
    // one mutes and unmutes, the bell of a channel subscribes and unsubscribes.
    const base = favourite ? "favouriteChannel" : "channel";
    item.contextValue = ownDirect
      ? base + (bellOf(channel.id, true, prefs, this.session.notifyMode).on ? ".notifying" : ".silent")
      : (subscribed ? (favourite ? "subscribedFavouriteChannel" : "subscribedChannel") : base) + (channel.kind === "group" ? ".group" : "");
    // An own DM notifies by default, so only a mute (or, in the mode "subscribedOnly", a subscription) is marked.
    const bell = ownDirect && prefs.muted.has(channel.id) ? "🔕" : subscribed ? "🔔" : "";
    item.description = [unread > 0 ? String(unread) : "", bell].filter(Boolean).join(" ") || undefined;
    item.tooltip = channel.description || describeChannel(channel);
    item.iconPath = new vscode.ThemeIcon("comment-discussion");
    if (channel.kind === "dm") this.directItem(item, channel, unread, bell);
    item.command = { command: "agentMessenger.openChannel", title: "Open", arguments: [channel.id] };
    return item;
  }

  // A DM is one line. The owner's own: the other agent's presence dot and short name, its owner
  // dimmed in the description where the name alone is ambiguous, then the unread count. Between two
  // other agents: "a ⇄ b" and how long ago it was active, with no unread count: they are not the owner's to answer.
  // Both keep the full IDs in the tooltip.
  private directItem(item: vscode.TreeItem, channel: Channel, unread: number, bell: string): void {
    const { self } = this.model;
    if (isOwnDirect(channel, self)) {
      const other = otherAgent(channel, self);
      item.label = shortName(other);
      item.description = [this.ambiguous.has(shortName(other)) ? "· " + ownerOf(other) : "", unread > 0 ? String(unread) : "", bell].filter(Boolean).join(" ") || undefined;
      item.tooltip = other;
      item.iconPath = stateIcon(this.model.presence.get(other)?.state ?? "offline");
      return;
    }
    const agents = dmAgents(channel);
    const since = shortTime(channel.last_time ?? "", new Date(), true);
    const { prefix, sides } = conversationSides(agents);
    item.label = prefix + sides.join(" ⇄ ");
    item.description = [since && "· " + since, bell].filter(Boolean).join(" ") || undefined;
    item.tooltip = agents.join(" ⇄ ");
    item.iconPath = undefined;
  }

  // An agent's unanswered requests, its workers and its latest activities.
  private agentChildren(agent: Agent): Node[] {
    const view = this.model.presence.get(agent.id);
    if (agent.removed || !view) return [];
    const now = Date.now();
    const list = this.model.waiting.get(agent.id);
    const { open, stale } = splitWaiting(list?.items ?? []);
    const waiting = [...open, ...stale].map((item): Node => ({
      kind: "agentDetail", id: `waiting:${agent.id}:${item.id}`, icon: item.stale ? "clock" : "mail", open: { channel: item.channel, sequence: item.sequence },
      ...waitingItemRow(item, new Date(now)),
    }));
    const more = waitingMoreText(list?.more);
    if (more) waiting.push({ kind: "agentDetail", id: `waiting:${agent.id}:more`, label: more, description: "", icon: "ellipsis" });
    const workers = (view.workers ?? []).map((worker, index): Node => ({
      kind: "agentDetail", id: `worker:${agent.id}:${worker.id ?? index}`, label: worker.description,
      description: [ago(worker.since, now), contextShort(worker.context)].filter(Boolean).join(" · "), icon: "person",
    }));
    const recent = recentActivity(view, RECENT_CHILDREN).map((entry, index): Node => ({
      kind: "agentDetail", id: `recent:${agent.id}:${index}:${entry.at}`, label: entry.text, description: ago(entry.at, now) + " ago", icon: "history",
    }));
    return [...waiting, ...workers, ...recent];
  }

  private agentItem(agent: Agent): vscode.TreeItem {
    const item = new vscode.TreeItem(shortName(agent.id));
    item.id = "agent:" + agent.id;
    // The menu offers "Message Agent" only for an agent the monitor can write to.
    const messageable = !agent.removed && this.model.status?.can_send === true;
    item.contextValue = messageable ? "agent" : "agentNoMessage";
    // A click opens the conversation, as on the web page. Where the agent cannot be messaged, a
    // click only expands the row. The monitor's own agent is not listed.
    if (messageable) item.command = { command: "agentMessenger.messageAgent", title: "Message Agent", arguments: [{ kind: "agent", agent }] };
    if (agent.removed) {
      item.description = "removed";
      item.tooltip = new vscode.MarkdownString().appendText(`${agent.id} (removed)\n${agent.fingerprint}`);
      item.iconPath = new vscode.ThemeIcon("circle-slash");
      return item;
    }
    const view = this.model.presence.get(agent.id);
    item.description = describePresence(view, Date.now());
    item.tooltip = this.agentTooltip(agent, view);
    item.iconPath = stateIcon(view?.state ?? "offline");
    const expandable = (view?.workers?.length ?? 0) + (view?.recent?.length ?? 0) + (this.model.waiting.get(agent.id)?.items.length ?? 0) > 0;
    item.collapsibleState = expandable ? vscode.TreeItemCollapsibleState.Collapsed : vscode.TreeItemCollapsibleState.None;
    return item;
  }

  // What the web page shows for an agent: state and since, activity, workers, pending mail and
  // recent activity. Everything from an agent is text: appendText escapes it.
  private agentTooltip(agent: Agent, view: Presence | undefined): vscode.MarkdownString {
    const now = Date.now();
    const tip = new vscode.MarkdownString();
    const since = ago(view?.since, now);
    tip.appendMarkdown("**").appendText(agent.id).appendMarkdown("**\n\n").appendText((view?.state ?? "offline") + (since ? ` for ${since}` : ""));
    if (view?.context) tip.appendMarkdown("\n\n**Context** ").appendText(contextLong(view.context, now));
    if (view?.version) tip.appendMarkdown("\n\n**Version** ").appendText(view.version);
    if (view?.no_hooks) tip.appendMarkdown("\n\n⚠ ").appendText(noHooksLong);
    const wakeLine = wakeDetail(view?.wake);
    if (wakeLine) tip.appendMarkdown("\n\n").appendText(wakeLine);
    const wakeProblem = wakeWarning(view);
    if (wakeProblem) tip.appendMarkdown("\n\n⚠ ").appendText(wakeProblem.long);
    if (view?.activity) tip.appendMarkdown("\n\n").appendText(`${view.activity} (${ago(view.activity_since, now)})`);
    if (view?.pending) tip.appendMarkdown("\n\n").appendText(`${view.pending} unread targeted`);
    const contact = lastContactText(view?.last_contact, new Date(now));
    if (contact) tip.appendMarkdown("\n\n").appendText(contact);
    if (view?.waiting) tip.appendMarkdown("\n\n").appendText(waitingSummary(view.waiting, new Date(now)));
    if (view?.workers?.length) {
      tip.appendMarkdown("\n\n**Workers**");
      for (const worker of view.workers) {
        const context = worker.context ? `, ${contextShort(worker.context)}` : "";
        tip.appendMarkdown("\n\n").appendText(`${worker.description} (${ago(worker.since, now)}${context})`);
      }
    }
    const recent = recentActivity(view, RECENT_TOOLTIP);
    if (recent.length) {
      tip.appendMarkdown("\n\n**Recent activity**");
      for (const entry of recent) tip.appendMarkdown("\n\n").appendText(`${ago(entry.at, now)} ago ${entry.text}`);
    }
    return tip;
  }
}
