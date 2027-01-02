import * as vscode from "vscode";
import { createChannel, inviteAgent } from "./channelAdmin";
import { ChatPanels } from "./chat";
import { isOwnDirect } from "./conversations";
import { newDirectMessage } from "./newDirect";
import { setNotifies } from "./notify";
import { Session } from "./session";
import { searchMessages } from "./searchPicker";
import { AgentMessengerTree, Node, SECTIONS } from "./tree";
import { UpdateChecker } from "./updates";
import { showNotifications } from "./notifications";
import { openUnreadMail, showUnreadIndicators, showVersions } from "./unread";

export function activate(context: vscode.ExtensionContext): void {
  const session = new Session(context);
  const chats = new ChatPanels(context, session);
  const updates = new UpdateChecker(context, session.log);
  // A view per section, so each folds and resizes like the Explorer's Outline and Timeline. Inside
  // Direct Messages and Agents the owner groups fold as tree rows.
  const views = SECTIONS.map((section) => {
    const tree = new AgentMessengerTree(session, section);
    const view = vscode.window.createTreeView(`agentMessenger.${section}`, { treeDataProvider: tree });
    view.onDidCollapseElement((event) => tree.setCollapsed(event.element, true));
    view.onDidExpandElement((event) => tree.setCollapsed(event.element, false));
    return { section, tree, view };
  });
  const channelsView = views.find(({ section }) => section === "channels")!.view;
  const conversations = views.find(({ section }) => section === "agentConversations")!.tree;
  const { tree: agentsTree, view: agentsView } = views.find(({ section }) => section === "agents")!;
  const showOfflineAgents = () => vscode.workspace.getConfiguration("agentMessenger").get<boolean>("showOfflineAgents", false);
  // The "+" of Direct Messages needs an agent to send as; the Agents toggle shows the opposite of the setting.
  const updateViews = () => {
    const { hiddenOffline, hiddenWaiting } = agentsTree.listedAgents();
    agentsView.description = hiddenOffline > 0 ? `${hiddenOffline} offline hidden` + (hiddenWaiting > 0 ? ` (${hiddenWaiting} waiting)` : "") : undefined;
    void vscode.commands.executeCommand("setContext", "agentMessenger.offlineAgentsShown", showOfflineAgents());
    void vscode.commands.executeCommand("setContext", "agentMessenger.hasFavourites", session.prefs.favourites.size > 0);
    void vscode.commands.executeCommand("setContext", "agentMessenger.canSend", session.model.status?.can_send === true);
  };
  updateViews();

  context.subscriptions.push(
    session,
    chats,
    updates,
    ...views.map(({ view }) => view),
    session.onDidChange(updateViews),
    showUnreadIndicators(session, channelsView, context.extension.packageJSON.version),
    showNotifications(session, chats),
    vscode.commands.registerCommand("agentMessenger.openUnreadMail", () => openUnreadMail(session)),
    vscode.commands.registerCommand("agentMessenger.showVersions", () => showVersions(session, context.extension.packageJSON.version)),
    vscode.commands.registerCommand("agentMessenger.login", () => session.login()),
    vscode.commands.registerCommand("agentMessenger.searchMessages", () => searchMessages(session, chats)),
    vscode.commands.registerCommand("agentMessenger.openChannel", (channelId: string) => chats.open(channelId)),
    vscode.commands.registerCommand("agentMessenger.openWaiting", (channelId: string, sequence: number) => chats.jumpTo(channelId, sequence).catch((error) => session.report(error))),
    vscode.commands.registerCommand("agentMessenger.addFavourite", (node: Node) => setFavourite(session, node, true)),
    vscode.commands.registerCommand("agentMessenger.removeFavourite", (node: Node) => setFavourite(session, node, false)),
    vscode.commands.registerCommand("agentMessenger.subscribe", (node: Node) => setBell(session, node, true)),
    vscode.commands.registerCommand("agentMessenger.unsubscribe", (node: Node) => setBell(session, node, false)),
    vscode.commands.registerCommand("agentMessenger.mute", (node: Node) => setBell(session, node, false)),
    vscode.commands.registerCommand("agentMessenger.unmute", (node: Node) => setBell(session, node, true)),
    vscode.commands.registerCommand("agentMessenger.messageAgent", (node: Node) => node.kind === "agent" && chats.openDirect(node.agent.id)),
    vscode.commands.registerCommand("agentMessenger.copyAgentId", (node: Node) => node.kind === "agent" && vscode.env.clipboard.writeText(node.agent.id)),
    vscode.commands.registerCommand("agentMessenger.inviteAgent", (node: Node) => node.kind === "channel" && inviteAgent(session, chats, node.channel.id)),
    vscode.commands.registerCommand("agentMessenger.createChannel", () => createChannel(session, chats)),
    vscode.commands.registerCommand("agentMessenger.newDirectMessage", () => newDirectMessage(session, chats)),
    vscode.commands.registerCommand("agentMessenger.showAllConversations", () => conversations.toggleShowAll()),
    vscode.commands.registerCommand("agentMessenger.showOfflineAgents", () => setShowOfflineAgents(true)),
    vscode.commands.registerCommand("agentMessenger.hideOfflineAgents", () => setShowOfflineAgents(false)),
    vscode.commands.registerCommand("agentMessenger.checkForUpdates", () => updates.check(true)),
    vscode.commands.registerCommand("agentMessenger.logout", () => session.logout()),
    vscode.workspace.onDidChangeConfiguration((change) => {
      if (change.affectsConfiguration("agentMessenger.url")) void session.start();
      if (change.affectsConfiguration("agentMessenger.notifications")) views.forEach(({ tree }) => tree.refresh()); // the bell of an own DM follows the mode
      if (change.affectsConfiguration("agentMessenger.showOfflineAgents")) {
        agentsTree.refresh();
        updateViews();
      }
    }),
  );
  void session.start();
  updates.start();
}

function setShowOfflineAgents(show: boolean): void {
  void vscode.workspace.getConfiguration("agentMessenger").update("showOfflineAgents", show, vscode.ConfigurationTarget.Global);
}

function setFavourite(session: Session, node: Node, favourite: boolean): void {
  if (node.kind === "channel") session.prefs.setFavourite(node.channel.id, favourite);
}

// The bell of a channel or own DM on (notify) or off (subscribe and unsubscribe, mute and unmute).
function setBell(session: Session, node: Node, on: boolean): void {
  if (node.kind === "channel") setNotifies(node.channel.id, isOwnDirect(node.channel, session.model.self), on, session.prefs, session.notifyMode);
}

export function deactivate(): void {}
