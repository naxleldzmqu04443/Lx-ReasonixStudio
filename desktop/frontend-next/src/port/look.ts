// look.ts — what the window is set in: a pack somebody authored, and the
// settings the reader made for themselves on top of it. They are kept apart
// because they answer to different people, and only the second one can be
// changed from inside the app.

export interface ThemeBackground {
  image: boolean;
  focusX: number;
  focusY: number;
  safeArea?: "left" | "center" | "right";
  // The same picture at rest and at work — a photo behind a transcript being
  // read is in the way, so a pack says how far it should recede.
  homeOpacity: number;
  taskOpacity: number;
  overlayStrength: number;
}

export interface ThemePack {
  id: string;
  name: string;
  author?: string;
  description?: string;
  active?: boolean;
  tokens: { light?: Record<string, string>; dark?: Record<string, string> };
  background?: ThemeBackground;
  hasPreview?: boolean;
  // Tokens the kernel dropped and why: an unknown name, or a value that could
  // not be let into a stylesheet. The pack still loads without them.
  warnings?: string[];
}

// What the user set for themselves, over whatever pack is active. Zero and ""
// mean "unset" rather than a value, so an untouched install draws from the
// stylesheet instead of from numbers written into a config.
export interface Appearance {
  // "zh" | "en" | "" to follow the machine. The interface's language only —
  // what the model answers in follows each message you write.
  language?: string;
  zoom?: number;
  readSize?: number;
  fontUi?: string;
  fontMono?: string;
  // Custom Studio surface preference. Missing means enabled so upgrades keep
  // the image workflow users already had.
  imageInputEnabled?: boolean;
  // Exposes the display-only show_image tool. Missing keeps upgrades enabled.
  showImageEnabled?: boolean;
  // Studio-only completion attention: toast delivery is conditional on the
  // finished conversation not already being visible.
  completionNotificationsEnabled?: boolean;
  // Enables durable AI-created conversation reminders. Missing means on.
  builtinTimerEnabled?: boolean;
  // Adds the background-job wait hint to the system prompt, so the AI bounds its
  // wait calls instead of blocking on a hung job. Missing means on.
  waitTimeoutHintEnabled?: boolean;
  // Prefixes each user turn with its send time ([yyyy-MM-dd HH:mm]) before it
  // reaches the model, and shows the clock next to the sender name in the
  // transcript. Missing means on, matching the other prompt-side switches.
  sendTimestampsEnabled?: boolean;
  // Exposes the bundled fixed-version Chromium browser tools. Missing means on.
  builtinBrowserEnabled?: boolean;
  // Authorizes explicit isolated browser contexts to ignore invalid/self-signed
  // HTTPS certificates. Missing means off.
  builtinBrowserAllowInvalidCertificates?: boolean;
  wallpaper?: Wallpaper;
}

export interface CompactionRatioSettings {
  ratio: number;
  defaultRatio: number;
}

export interface Wallpaper {
  // Content-addressed, so the bytes at this address never change.
  url: string;
  opacity: number;
  dim: number;
  focusX: number;
  focusY: number;
}
