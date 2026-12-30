// Types for the latchadmin resource's scripting API: server events, client events and exports.
// Copy this file into your resource (it ships in resources/latchadmin/types/) and see docs/scripting.md in
// https://github.com/heylatch/latchadmin for what each one means.
//
// Server:
//   const la = Imports.get('latchadmin') as unknown as LatchAdmin.Exports
//   Events.on('latchadmin:godmode', (raw) => { const e = raw as LatchAdmin.ToggleEvent; ... })
// With Arcane MP's types, let Events.on type the handlers for you (in one file of your server build):
//   declare global { interface EventMap extends LatchAdmin.ServerEventArgs {} }
// and in your client build:
//   declare global { interface EventMap extends LatchAdmin.ClientEventArgs {} }
// To get your game's player type in the payloads instead of unknown:
//   declare global { namespace LatchAdmin { interface Config { player: Player } } }

declare namespace LatchAdmin {
  /** Extend this to set the player type: interface Config { player: Player } */
  interface Config {}
  /** The game's own player object (Arcane MP: Player). unknown until Config says otherwise. */
  type GamePlayer = Config extends { player: infer P } ? P : unknown

  /**
   * Where an action came from. menu: an admin in the in-game menu (by is set); panel: LatchAdmin's web panel;
   * script: a resource through these exports (script is its label); game: the player or the game itself.
   */
  type Source = 'menu' | 'panel' | 'script' | 'game'

  type Permission =
    | 'players.view'
    | 'players.whitelist'
    | 'players.kick'
    | 'players.ban'
    | 'players.reports'
    | 'ingame.self'
    | 'ingame.players'
    | 'ingame.world'
    | 'console.write'

  interface Position {
    x: number
    y: number
    z: number
  }

  /** A player in an event. player and playerId are null when they aren't online. */
  interface PlayerRef {
    player: GamePlayer | null
    playerId: number | string | null
    /** 32 lowercase hex characters */
    accountId: string
    name: string
  }

  /** The admin who did it from the in-game menu. */
  interface Admin extends PlayerRef {
    /** their LatchAdmin username */
    user: string
  }

  interface Base {
    /** The admin, when the action came from the in-game menu; null otherwise. */
    by: Admin | null
    source: Source
    /** The label a script gave (source 'script'). */
    script?: string
    /** The panel user, when known (source 'panel'). */
    user?: string
  }

  type PlayerEvent = Base & PlayerRef
  type ToggleEvent = PlayerEvent & { on: boolean }
  type FreezeEvent = PlayerEvent & { on: boolean; position?: Position }
  type PositionEvent = PlayerEvent & { position: Position }
  type BringEvent = PlayerEvent & { to: PlayerRef; position: Position }
  type KickEvent = PlayerEvent & { reason: string }
  type WarnEvent = PlayerEvent & { reason: string; warnId: string }
  type WarnAcknowledgedEvent = PlayerEvent & { warnId: string }
  /** hours 0 = permanent; until is an ISO time, '' when permanent. */
  type BanEvent = PlayerEvent & {
    reason: string
    hours: number
    until: string
    banId: string
    /** true when the server's rule for repeated warnings banned them (it follows the warn event). */
    automatic?: boolean
  }
  type UnbanEvent = Base & Partial<PlayerRef> & { banId: string }
  type WeatherEvent = Base & { weather: string; label: string }
  type TimeEvent = Base & { hour: number; minute: number }
  /** 0 spring, 1 summer, 2 autumn, 3 winter */
  type SeasonEvent = Base & { season: 0 | 1 | 2 | 3; label: string }
  type AnnounceEvent = Base & { title: string; text: string }
  type RestartWarningEvent = Base & { seconds: number; title: string; text: string }
  type AdminJoinedEvent = PlayerEvent & { user: string; perms: Permission[] }
  type RejectedEvent = PlayerEvent & {
    why: 'whitelist' | 'adminsOnly' | 'ban' | 'starting' | 'queueFull'
    discordName: string
    banId?: string
    matchedBy?: 'accountId' | 'steamId' | 'discordId' | 'hardwareId'
  }
  type LinkedEvent = PlayerEvent & { user: string }
  /** The player is the one who wrote the report. */
  type ReportedEvent = PlayerEvent & { reportId: string; text: string }
  /** The player is the one who wrote the report; the fields are missing when that isn't known. */
  type ReportEvent = Base & Partial<PlayerRef> & { reportId: string }
  /** player is null: they're still at the door. position 1 is next. */
  type QueuedEvent = PlayerEvent & { position: number; total: number; priority: boolean }
  type QueueAdmittedEvent = PlayerEvent & { waitedSeconds: number }

  /** Payload of each action, by name (latchadmin:<name>). */
  interface Actions {
    noclip: ToggleEvent
    godmode: ToggleEvent
    invisible: ToggleEvent
    heal: PlayerEvent
    revive: PlayerEvent
    freeze: FreezeEvent
    goto: PositionEvent
    bring: BringEvent
    waypoint: PositionEvent
    teleport: PositionEvent
    kick: KickEvent
    warn: WarnEvent
    warnAcknowledged: WarnAcknowledgedEvent
    ban: BanEvent
    unban: UnbanEvent
    weather: WeatherEvent
    time: TimeEvent
    season: SeasonEvent
    announce: AnnounceEvent
    restartWarning: RestartWarningEvent
    menuOpened: PlayerEvent
    /** Once for every menuOpened, whoever closed it; by is null unless the admin did (source 'menu'). */
    menuClosed: PlayerEvent
    adminJoined: AdminJoinedEvent
    rejected: RejectedEvent
    whitelistAdded: PlayerEvent
    whitelistRemoved: PlayerEvent
    requestApproved: PlayerEvent
    linked: LinkedEvent
    reported: ReportedEvent
    reportClaimed: ReportEvent
    reportClosed: ReportEvent
    queued: QueuedEvent
    queueAdmitted: QueueAdmittedEvent
  }
  type ActionName = keyof Actions

  /** latchadmin:action carries every one of them, with action set to the name. */
  type ActionEvent = { [K in ActionName]: Actions[K] & { action: K } }[ActionName]

  /** Server events by full name. */
  type ServerEvents = { [K in ActionName as `latchadmin:${K}`]: Actions[K] } & { 'latchadmin:action': ActionEvent }
  /** For Arcane MP's EventMap: one argument each. */
  type ServerEventArgs = { readonly [K in keyof ServerEvents]: [e: ServerEvents[K]] }

  /** Local events on a player's own client, about that player. */
  interface ClientEvents {
    'latchadmin:godmode': { on: boolean }
    'latchadmin:noclip': { on: boolean }
    'latchadmin:invisible': { on: boolean }
    'latchadmin:frozen': { on: boolean }
    'latchadmin:warned': { warnId: string; title: string; reason: string }
  }
  type ClientEventArgs = { readonly [K in keyof ClientEvents]: [e: ClientEvents[K]] }

  /** A player handle, a player id, or (where it says so) an account id. */
  type PlayerArg = GamePlayer | number | string

  interface Result {
    ok: boolean
    /** Why it didn't happen, in a sentence you can show. */
    error?: string
  }
  interface WarnResult extends Result {
    /** true when the server's rule for repeated warnings banned the player with this one. */
    banned?: boolean
    /** When that ban ends (ISO time), '' when permanent. */
    until?: string
  }
  interface QueueState {
    /** Whether players wait in line when the server is full: turned on, supported, and the slots are known. */
    on: boolean
    /** Player slots, 0 when unknown. */
    slots: number
    /**
     * Slots kept for linked admins and the priority list: everyone else gets in only while more than this many are
     * free, so they stay empty even while admins are online.
     */
    reserved: number
    /** How many players are waiting now. */
    waiting: number
  }
  interface ChangeResult extends Result {
    /** false when the player already was that way (no event then) */
    changed?: boolean
  }

  /** The actions a guard can refuse. */
  type GuardAction =
    | 'noclip'
    | 'godmode'
    | 'invisible'
    | 'heal'
    | 'revive'
    | 'freeze'
    | 'goto'
    | 'bring'
    | 'waypoint'
    | 'teleport'
    | 'weather'
    | 'time'
    | 'season'
    | 'announce'
    | 'kick'
    | 'warn'
    | 'ban'
    | 'unban'
    | 'whitelistAdded'
    | 'whitelistRemoved'
    | 'requestApproved'

  /** What a guard sees: the event as it would be raised (before it happens), with action set. */
  type GuardEvent<A extends GuardAction | '*'> = A extends GuardAction ? Actions[A] & { action: A } : { [K in GuardAction]: Actions[K] & { action: K } }[GuardAction]
  /** false or a reason refuses; anything else lets it go ahead. */
  type GuardVerdict = boolean | string | null | undefined | void

  interface Caps {
    connecting: boolean
    kick: boolean
    teleport: boolean
    godmode: boolean
    noclip: boolean
    freeze: boolean
    invisible: boolean
    heal: boolean
    revive: boolean
    weather: boolean
    time: boolean
    season: boolean
    waypoint: boolean
    menu: boolean
  }

  interface Exports {
    // --- queries (answer at once) ---
    /** The resource's version, e.g. "2.3.0". */
    version(): string
    /** A linked admin with at least one in-game power (ingame.self, ingame.players or ingame.world). */
    isAdmin(player: PlayerArg): boolean
    isNoclip(player: PlayerArg): boolean
    isGodmode(player: PlayerArg): boolean
    isInvisible(player: PlayerArg): boolean
    isFrozen(player: PlayerArg): boolean
    /** Whether the player is a linked admin with this permission here. */
    hasPermission(player: PlayerArg, perm: Permission): boolean
    adminOf(player: PlayerArg): { user: string; perms: Permission[] } | null
    /** Linked admins online now. */
    admins(): Array<PlayerRef & { user: string; perms: Permission[] }>
    permissions(): Permission[]
    /** The key that opens the admin menu, e.g. "F10". */
    menuKey(): string
    /** What this game supports; actions it doesn't support answer { ok: false }. */
    caps(): Caps
    weathers(): Array<{ id: string; label: string }>
    seasons(): Array<{ id: number; label: string }>
    guardable(): GuardAction[]
    queue(): QueueState
    /** Place in line by account id: 1 is next, 0 when they aren't waiting. */
    queuePosition(accountId: string): number

    // --- game-side actions (by: your label in logs and events, 1-40 of A-Z a-z 0-9 space _ . : -) ---
    setNoclip(player: PlayerArg, on: boolean, by?: string): Promise<ChangeResult>
    setGodmode(player: PlayerArg, on: boolean, by?: string): Promise<ChangeResult>
    setInvisible(player: PlayerArg, on: boolean, by?: string): Promise<ChangeResult>
    freeze(player: PlayerArg, on: boolean, by?: string): Promise<ChangeResult>
    heal(player: PlayerArg, by?: string): Promise<Result>
    /** Refused when the player isn't down. */
    revive(player: PlayerArg, by?: string): Promise<Result>
    /** Exact position, no snapping to the ground. */
    teleport(player: PlayerArg, x: number, y: number, z: number, by?: string): Promise<Result>
    /** Puts target next to to (same area). */
    bring(target: PlayerArg, to: PlayerArg, by?: string): Promise<Result>
    /** A weather id from weathers(). */
    setWeather(name: string, by?: string): Promise<Result>
    setTime(hour: number, minute: number, by?: string): Promise<Result>
    setSeason(season: 0 | 1 | 2 | 3, by?: string): Promise<Result>

    // --- through LatchAdmin (logged and checked there; a script ranks below every panel user) ---
    kick(player: PlayerArg, reason: string, by?: string): Promise<Result>
    /** player: online player or account id. */
    warn(player: PlayerArg, reason: string, by?: string): Promise<WarnResult>
    /** player: online player or account id. hours: 0 permanent, 1 to 8760. */
    ban(player: PlayerArg, options: { reason: string; hours: number; by?: string }): Promise<Result>
    unban(banId: string, by?: string): Promise<Result>
    announce(title: string, text: string, by?: string): Promise<Result>
    whitelistAdd(accountId: string, name: string, by?: string): Promise<Result>
    whitelistRemove(accountId: string, by?: string): Promise<Result>

    // --- guards ---
    /**
     * Runs fn before every menu or script action of that kind ('*' for all). Return false or a reason to refuse it;
     * the admin sees the reason. Pass your resource name to have it removed when your resource stops.
     * Guards are asked before something is switched on, never before it goes off: switching noclip, godmode or
     * invisibility off and letting a frozen player go can't be refused.
     * Returns the guard's id, or null when the action name or fn isn't usable (or 64 guards exist).
     */
    addGuard<A extends GuardAction | '*'>(action: A, fn: (e: GuardEvent<A>) => GuardVerdict | Promise<GuardVerdict>, resource?: string): string | null
    removeGuard(id: string): boolean
  }
}
