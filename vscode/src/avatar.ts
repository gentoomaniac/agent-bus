// An agent's initials tile, as the web page draws it (internal/monitor/web/index.html, "avatars"):
// the rules are the same, so an agent has the same tile in both.

const MIN_TEXT_CONTRAST = 4.5; // WCAG AA, for the white initials

// Two initials from the ID's words ("claude-code-7" is CC), "?" for an ID without letters or digits.
export function initialsOf(agentId: string): string {
  const words = agentId.split(/[^\p{L}\p{N}]+/u).filter(Boolean);
  const letters = words.length > 1 ? [words[0], words[1]].map((word) => Array.from(word)[0]) : Array.from(words[0] ?? "?").slice(0, 2);
  return letters.join("").toUpperCase();
}

function hslHex(hue: number, saturation: number, lightness: number): string {
  const k = (n: number) => (n + hue / 30) % 12;
  const a = saturation * Math.min(lightness, 1 - lightness);
  const channels = [0, 8, 4].map((n) => 255 * (lightness - a * Math.max(-1, Math.min(k(n) - 3, 9 - k(n), 1))));
  return "#" + channels.map((c) => Math.round(c).toString(16).padStart(2, "0")).join("");
}

function luminance(hex: string): number {
  const [r, g, b] = [1, 3, 5].map((at) => {
    const v = parseInt(hex.slice(at, at + 2), 16) / 255;
    return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

const contrastWithWhite = (hex: string): number => 1.05 / (luminance(hex) + 0.05);

// A hue from the ID (FNV-1a), darkened until the white initials can be read.
export function avatarColor(agentId: string): string {
  let hash = 2166136261;
  for (const character of agentId) hash = Math.imul(hash ^ character.codePointAt(0)!, 16777619) >>> 0;
  const hue = hash % 360;
  let lightness = 0.5;
  let color = hslHex(hue, 0.55, lightness);
  while (contrastWithWhite(color) < MIN_TEXT_CONTRAST && lightness > 0.1) color = hslHex(hue, 0.55, (lightness -= 0.02));
  return color;
}
