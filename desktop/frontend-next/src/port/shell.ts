// What a turn runs inside: the shell commands are handed to, and how much of
// the model's window is left.
// GET /context: how full the window is, and what is filling it. The classes
// are measured with the same estimator the compaction thresholds use.
export interface ContextBreakdown {
  used: number;
  window: number;
  system: number;
  tools: number;
  user: number;
  reply: number;
  output: number;
  compactAt: number;
  compactionCount: number;
  // LLM requests that came back with a usage bill — the rail's "请求次数".
  requestCount: number;
}

// One interpreter this machine really has. path is where it was probed, so a
// host carrying two bashes offers two rows instead of one ambiguous name.
export interface ShellOption {
  name: string;
  path: string;
  version?: string;
  supportsAndAnd: boolean;
  // What saveShell takes to select this one.
  prefer: string;
}

// The shell tool's interpreter as the editor needs it. options is what was
// found on this machine — never a fixed list, because offering a shell that is
// not installed is a switch that breaks every command it accepts.
export interface ShellSettings {
  prefer: string;
  path?: string;
  effective: ShellOption;
  auto: ShellOption;
  options?: ShellOption[];
  platform: string;
}
