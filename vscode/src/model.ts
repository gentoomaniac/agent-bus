import { Api } from "./api";
import { insertMessage, isTargeted } from "./messages";
import { SseEvent } from "./sse";
import { Agent, Channel, Message, Presence, Status, WaitingItem } from "./types";

// Where the last-read sequence of each channel is kept between sessions.
export interface ReadStore {
  get(channelId: string): number | undefined;
  set(channelId: string, sequence: number): void;
}

const TAIL_LIMIT = 1000; // the most the API returns at once
const PAGE = 100; // messages in one request for older history
const NEWEST = Number.MAX_SAFE_INTEGER; // as `before`, it asks for the channel's newest page
const UNREAD_PRELOAD = 500; // at most this many messages are loaded on opening to reach the unseen ones

// What the monitor knows, as seen by this extension: the snapshot, plus the events since.
export class Model {
  status: Status | undefined;
  channels: Channel[] = [];
  agents: Agent[] = [];
  presence = new Map<string, Presence>();
  waiting = new Map<string, WaitingItem[]>(); // what each agent that waits on something has not answered
  live = false; // the event stream is open
  private seen = false; // the first refresh succeeded
  private snapshot = ""; // what the last read of the state returned, as JSON
  private waitingCounts = new Map<string, string>(); // each agent's waiting count, as JSON, when its list was read
  private pollTimer: ReturnType<typeof setInterval> | undefined;
  private messages = new Map<string, Message[]>();
  private exhausted = new Set<string>(); // channels whose oldest message is loaded
  private olderLoads = new Map<string, Promise<void>>(); // reads of older history under way, one per channel
  private listeners = new Set<() => void>();

  constructor(readonly api: Api, private readonly lastReads: ReadStore) {}

  onChange(listener: () => void): { dispose(): void } {
    this.listeners.add(listener);
    return { dispose: () => this.listeners.delete(listener) };
  }

  private changed(): void {
    for (const listener of this.listeners) listener();
  }

  get self(): string {
    return this.status?.agent ?? "";
  }

  setLive(live: boolean): void {
    this.live = live;
    this.changed();
  }

  messagesOf(channelId: string): Message[] {
    return this.messages.get(channelId) ?? [];
  }

  lastRead(channelId: string): number {
    return this.lastReads.get(channelId) ?? 0;
  }

  // The monitor counts unread messages (the extension holds only a tail of each channel). Its count
  // is of the read marker it had when it counted; a marker at the newest message, set here or by
  // another client, means none, and events keep the count up in between.
  unreadCount(channelId: string): number {
    const channel = this.channels.find((c) => c.id === channelId);
    return channel && this.lastRead(channelId) < channel.last_sequence ? channel.unread : 0;
  }

  targetedUnreadCount(): number {
    return this.targetedUnreadChannels().reduce((sum, [, count]) => sum + count, 0);
  }

  // Channels with unread mail for the monitor's agent, in channel order, with the count.
  targetedUnreadChannels(): [Channel, number][] {
    const result: [Channel, number][] = [];
    for (const channel of this.channels) {
      if (this.unreadCount(channel.id) > 0 && channel.targeted_unread > 0) result.push([channel, channel.targeted_unread]);
    }
    return result;
  }

  // Reads the whole state again, after every (re)connect. At the first refresh a channel without a
  // stored last-read sequence counts as read up to now, so the first start does not report the whole
  // history as unread. A channel that appears later starts unread: its first message is news. Then
  // every channel that has messages loaded gets those it missed. The others load their history when
  // a panel opens: the unread counts come from the monitor.
  async refresh(): Promise<void> {
    await this.readState();
    await Promise.all(this.channels.map((channel) => this.loadNewer(channel)));
    this.seen = true;
    this.changed();
  }

  // Reads channels, agents, status and presence, but no messages, and announces only a change: this
  // is what the web page does every REFRESH_MS, so a new channel or agent shows up without a reconnect.
  async refreshState(): Promise<void> {
    if (await this.readState()) this.changed();
  }

  // Calls refreshState every `intervalMs` until stopPolling. A read still under way is not started twice.
  startPolling(intervalMs: number, onError: (error: unknown) => void): void {
    if (this.pollTimer) return;
    let reading = false;
    this.pollTimer = setInterval(() => {
      if (reading) return;
      reading = true;
      this.refreshState().catch(onError).finally(() => (reading = false));
    }, intervalMs);
  }

  stopPolling(): void {
    clearInterval(this.pollTimer);
    this.pollTimer = undefined;
  }

  // The answer says whether anything differs from the last read.
  private async readState(): Promise<boolean> {
    const [status, channels, agents, presence] = await Promise.all([this.api.status(), this.api.channels(), this.api.agents(), this.api.presence()]);
    const snapshot = JSON.stringify([status, channels, agents, presence]);
    if (snapshot === this.snapshot) return false;
    this.snapshot = snapshot;
    this.status = status;
    this.channels = channels ?? [];
    this.agents = agents ?? [];
    this.presence = new Map((presence ?? []).map((view) => [view.agent, view]));
    for (const channel of this.channels) {
      if (!this.seen && this.lastReads.get(channel.id) === undefined) this.lastReads.set(channel.id, channel.last_sequence);
    }
    await this.readWaiting();
    return true;
  }

  // Reads the list of each agent whose waiting count changed since its list was read, and forgets
  // the lists of agents that wait on nothing now. A list that cannot be read is tried again at the
  // next read of the state, which the cleared snapshot forces.
  private async readWaiting(): Promise<void> {
    for (const agent of [...this.waiting.keys()]) {
      if (this.presence.get(agent)?.waiting) continue;
      this.waiting.delete(agent);
      this.waitingCounts.delete(agent);
    }
    await Promise.all([...this.presence.values()].filter((view) => view.waiting).map(async (view) => {
      const counts = JSON.stringify(view.waiting);
      if (this.waitingCounts.get(view.agent) === counts) return;
      try {
        this.waiting.set(view.agent, (await this.api.waiting(view.agent)).items);
        this.waitingCounts.set(view.agent, counts);
      } catch {
        this.snapshot = "";
      }
    }));
  }

  private async loadNewer(channel: Channel): Promise<void> {
    const list = this.messagesOf(channel.id);
    while (list.length > 0 && channel.last_sequence > list[list.length - 1].sequence) {
      const page = await this.api.messages(channel.id, list[list.length - 1].sequence, TAIL_LIMIT);
      this.insert(channel.id, page);
      if (page.length < TAIL_LIMIT) return;
    }
  }

  // Makes sure at least `wanted` messages of the channel are loaded, if it has that many.
  async loadHistory(channelId: string, wanted: number): Promise<void> {
    while (this.messagesOf(channelId).length < wanted && this.hasOlder(channelId)) await this.loadOlder(channelId);
  }

  // Loads older pages until the messages after the last-read sequence are held, up to UNREAD_PRELOAD
  // messages, so that the "New" divider sits above the first unseen one.
  async loadUnread(channelId: string): Promise<void> {
    while (this.hasOlder(channelId) && this.messagesOf(channelId).length < UNREAD_PRELOAD
      && (this.messagesOf(channelId)[0]?.sequence ?? Infinity) > this.lastRead(channelId)) await this.loadOlder(channelId);
  }

  // Loads the page of messages before the oldest one held, or the newest page when none is held.
  // Asking again while a page is on its way waits for that page.
  loadOlder(channelId: string): Promise<void> {
    let load = this.olderLoads.get(channelId);
    if (!load) {
      load = this.readOlder(channelId).finally(() => this.olderLoads.delete(channelId));
      this.olderLoads.set(channelId, load);
    }
    return load;
  }

  private async readOlder(channelId: string): Promise<void> {
    const page = await this.api.messagesBefore(channelId, this.messagesOf(channelId)[0]?.sequence ?? NEWEST, PAGE);
    this.insert(channelId, page);
    if (page.length < PAGE) this.exhausted.add(channelId);
    this.changed();
  }

  // Whether the monitor may hold messages older than the oldest loaded: until a page comes back short.
  hasOlder(channelId: string): boolean {
    return this.channels.some((channel) => channel.id === channelId) && !this.exhausted.has(channelId);
  }

  private insert(channelId: string, incoming: Message[]): Message[] {
    let list = this.messages.get(channelId);
    if (!list) this.messages.set(channelId, (list = []));
    return incoming.filter((message) => insertMessage(list, message));
  }

  // Takes a new message into the monitor's counts. One at or below the channel's last sequence is in
  // them already: the answer that listed the channel came after the monitor stored it.
  private count(channel: Channel, message: Message): void {
    if (message.sequence > channel.last_sequence) {
      if (this.lastRead(channel.id) >= channel.last_sequence) channel.unread = channel.targeted_unread = 0;
      if (message.from !== this.self) {
        channel.unread++;
        if (isTargeted(message, this.self)) channel.targeted_unread++;
      }
      if (message.time) channel.last_time = message.time;
    }
    channel.last_sequence = Math.max(channel.last_sequence, message.sequence);
  }

  markRead(channelId: string): void {
    const list = this.messagesOf(channelId);
    const sequence = list.length > 0 ? list[list.length - 1].sequence : 0;
    if (sequence > this.lastRead(channelId)) {
      this.lastReads.set(channelId, sequence);
      this.changed();
    }
  }

  // Applies one event of the stream. A message that is already known (same channel and
  // sequence) changes nothing; the answer is the message when it was new.
  async apply(event: SseEvent): Promise<Message | undefined> {
    if (event.event === "presence") {
      const view = JSON.parse(event.data) as Presence;
      this.presence.set(view.agent, view);
      this.changed();
      return undefined;
    }
    if (event.event !== "message") return undefined;
    const message = JSON.parse(event.data) as Message;
    const known = this.messagesOf(message.channel).some((other) => other.sequence === message.sequence);
    if (!this.channels.some((channel) => channel.id === message.channel)) await this.refresh();
    const channel = this.channels.find((c) => c.id === message.channel);
    if (channel) this.count(channel, message);
    const [added] = this.insert(message.channel, [message]);
    if (added) this.changed();
    return added ?? (known ? undefined : message); // the refresh above may have loaded a new channel's first message
  }
}
