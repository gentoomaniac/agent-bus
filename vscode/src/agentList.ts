import { byOwner, ownerOf, shortName } from "./names";

// An agent without a live session; one with no presence record counts as offline too.
export function isOffline(state: string | undefined): boolean {
  return state === undefined || state === "offline";
}

// Orders agent IDs for the Agents list: by owner, then online before offline, then by name. Among the
// online ones the name decides, not the state, so a row does not jump when its agent goes from
// working to idle.
export function byOwnerOnlineFirst(offline: (id: string) => boolean): (a: string, b: string) => number {
  return (a, b) => ownerOf(a).localeCompare(ownerOf(b)) || Number(offline(a)) - Number(offline(b)) || shortName(a).localeCompare(shortName(b));
}

// Orders agent IDs for a flat list such as the agent picker: online before offline, then as byOwner.
export function onlineFirst(offline: (id: string) => boolean): (a: string, b: string) => number {
  return (a, b) => Number(offline(a)) - Number(offline(b)) || byOwner(a, b);
}

// The agents the Agents list shows, in order, how many offline ones it leaves out and how many of
// those wait on a request. Offline agents stay out even when they wait: showing them is the
// owner's setting, and the count says what is behind it.
export function visibleAgents(
  ids: string[], offline: (id: string) => boolean, showOffline: boolean, waiting: (id: string) => boolean = () => false,
): { shown: string[]; hiddenOffline: number; hiddenWaiting: number } {
  const sorted = [...ids].sort(byOwnerOnlineFirst(offline));
  if (showOffline) return { shown: sorted, hiddenOffline: 0, hiddenWaiting: 0 };
  const shown = sorted.filter((id) => !offline(id));
  const hidden = sorted.filter(offline);
  return { shown, hiddenOffline: hidden.length, hiddenWaiting: hidden.filter(waiting).length };
}
