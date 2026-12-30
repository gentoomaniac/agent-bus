import { dmAgents, ownerOf, shortName } from "./names";
import { Channel } from "./types";

// Agent-to-agent conversations show when active within this long; the rest hides behind "Show all".
export const RECENT_CONVERSATION_MS = 24 * 60 * 60 * 1000;

// A DM the monitor's own agent is a party of: the owner's conversations, as opposed to those of
// two other agents, which the monitor only reads. Without an identity none is.
export function isOwnDirect(channel: Channel, self: string): boolean {
  return channel.kind === "dm" && self !== "" && dmAgents(channel).includes(self);
}

// The agent on the other side of an own DM.
export function otherAgent(channel: Channel, self: string): string {
  return dmAgents(channel).find((id) => id !== self) ?? self;
}

// When the channel last had a message, as milliseconds; 0 for a channel without a time.
function lastActivity(channel: Channel): number {
  return Date.parse(channel.last_time ?? "") || 0;
}

// Orders channels by their newest message, newest first. Where no time is known the sequence decides.
export function byActivity(a: Channel, b: Channel): number {
  return lastActivity(b) - lastActivity(a) || b.last_sequence - a.last_sequence;
}

// The short names that belong to more than one known agent ("dk2@stealth" and "dk2@gentoobox").
export function ambiguousNames(agentIds: string[]): Set<string> {
  const idsByName = new Map<string, Set<string>>();
  for (const id of agentIds) idsByName.set(shortName(id), (idsByName.get(shortName(id)) ?? new Set()).add(id));
  return new Set([...idsByName].filter(([, ids]) => ids.size > 1).map(([name]) => name));
}

// An agent's short name, with " · owner" only where the name alone does not say which agent.
export function displayName(agentId: string, ambiguous: ReadonlySet<string>): string {
  return ambiguous.has(shortName(agentId)) ? `${shortName(agentId)} · ${ownerOf(agentId)}` : shortName(agentId);
}

// How an agent conversation reads: the bare short names, "dk2 ⇄ dk2-worker". When both sides share
// a short name only their owners tell them apart: "dk2: gentoobox ⇄ stealth". `prefix` is the
// shared name and its colon, empty otherwise.
export function conversationSides(agentIds: string[]): { prefix: string; sides: string[] } {
  const [first, second] = agentIds;
  if (agentIds.length === 2 && shortName(first) === shortName(second)) return { prefix: shortName(first) + ": ", sides: agentIds.map(ownerOf) };
  return { prefix: "", sides: agentIds.map(shortName) };
}

export interface Conversations {
  own: Channel[]; // newest first
  agents: Channel[]; // newest first
  recentAgents: Channel[]; // those of `agents` active within RECENT_CONVERSATION_MS
}

// Splits the DMs into the owner's own and those between other agents, each newest first.
export function splitDirects(channels: Channel[], self: string, now: number): Conversations {
  const directs = channels.filter((channel) => channel.kind === "dm").sort(byActivity);
  const agents = directs.filter((channel) => !isOwnDirect(channel, self));
  return {
    own: directs.filter((channel) => isOwnDirect(channel, self)),
    agents,
    recentAgents: agents.filter((channel) => now - lastActivity(channel) < RECENT_CONVERSATION_MS),
  };
}
