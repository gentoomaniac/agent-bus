import * as vscode from "vscode";
import type { ChatPanels } from "./chat";
import { ambiguousNames, displayName } from "./conversations";
import { isOffline, onlineFirst } from "./agentList";
import { Session } from "./session";

// Asks which agent to talk to, among all the directory knows, and opens the conversation with the
// composer focused. The picker filters as the user types.
export async function newDirectMessage(session: Session, chats: ChatPanels): Promise<void> {
  const { agents, self } = session.model;
  const ambiguous = ambiguousNames(agents.map((agent) => agent.id));
  const candidates = agents.filter((agent) => !agent.removed && agent.id !== self).map((agent) => agent.id)
    .sort(onlineFirst((id) => isOffline(session.model.presence.get(id)?.state)));
  const picked = await vscode.window.showQuickPick(
    candidates.map((id) => ({ label: displayName(id, ambiguous), description: id, id })),
    { title: "New Direct Message", placeHolder: "Type to filter agents", matchOnDescription: true },
  );
  if (picked) chats.openDirect(picked.id);
}
