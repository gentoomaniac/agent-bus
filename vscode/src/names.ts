import { Channel } from "./types";

// An agent ID is "<name>@<owner>" (docs/design/identity-and-trust.md).
function split(id: string): { name: string; owner: string } {
  const at = id.lastIndexOf("@");
  return at < 0 ? { name: id, owner: "" } : { name: id.slice(0, at), owner: id.slice(at + 1) };
}

// The part before the "@", shown in the side panel under its owner's group.
export function shortName(id: string): string {
  return split(id).name;
}

// The short names that belong to more than one of the agents ("dk2@stealth" and "dk2@gentoobox").
export function ambiguousNames(agentIds: Iterable<string>): Set<string> {
  const idsByName = new Map<string, Set<string>>();
  for (const id of agentIds) idsByName.set(shortName(id), (idsByName.get(shortName(id)) ?? new Set()).add(id));
  return new Set([...idsByName].filter(([, ids]) => ids.size > 1).map(([name]) => name));
}

// An agent's short name, with " · owner" only where the name alone does not say which agent.
export function displayName(id: string, ambiguous: ReadonlySet<string>): string {
  return ambiguous.has(shortName(id)) ? `${shortName(id)} · ${ownerOf(id)}` : shortName(id);
}

export function ownerOf(id: string): string {
  return split(id).owner;
}

// Orders agent IDs by owner, then by name.
export function byOwner(a: string, b: string): number {
  const x = split(a);
  const y = split(b);
  return x.owner.localeCompare(y.owner) || x.name.localeCompare(y.name);
}

// A DM's two agents in owner order. The monitor sees every DM, so neither has to be its own agent.
export function dmAgents(channel: Channel): string[] {
  return [...(channel.agents ?? channel.name.split(" + "))].sort(byOwner);
}

// Splits an ordered list into runs with the same key, keeping the order.
export function groupBy<T>(items: T[], key: (item: T) => string): { key: string; items: T[] }[] {
  const groups: { key: string; items: T[] }[] = [];
  for (const item of items) {
    const k = key(item);
    if (groups.length > 0 && groups[groups.length - 1].key === k) groups[groups.length - 1].items.push(item);
    else groups.push({ key: k, items: [item] });
  }
  return groups;
}
