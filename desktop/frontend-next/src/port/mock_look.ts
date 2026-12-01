import { HttpError } from "./port";
import type { Appearance, CompactionRatioSettings, ScheduleSnapshot } from "./port";
import { STORAGE as LANG } from "../i18n";

// The appearance half of the fixture. It is held in memory rather than written
// anywhere: there is no config behind a fixture, but the controls still have to
// behave — a slider that snaps back reads as broken, not as unsaved.
//
// Chained into MockPort the way the other faces are, so the class satisfies
// AgentPort in one declaration and each subject keeps its own file.
export class MockLook {
  // The kernel remembers the interface language in its config, so a reload
  // comes back in the language you chose. A fixture that started blank instead
  // reported "follow the machine" on every reload and yanked the window back —
  // the switch looked broken in development and nowhere else.
  private look: Appearance = { language: localStorage.getItem(LANG) ?? undefined, builtinTimerEnabled: true, waitTimeoutHintEnabled: true, builtinBrowserEnabled: true };
  private ratio: CompactionRatioSettings = { ratio: 0.85, defaultRatio: 0.85 };

  async appearance(): Promise<Appearance> {
    return this.look;
  }

  async saveAppearance(look: Appearance): Promise<Appearance> {
    this.look = { ...look, wallpaper: this.look.wallpaper && { ...this.look.wallpaper, ...look.wallpaper } };
    return this.look;
  }

  async compactionRatio(): Promise<CompactionRatioSettings> {
    return { ...this.ratio };
  }

  async saveCompactionRatio(ratio: number): Promise<CompactionRatioSettings> {
    if (!Number.isFinite(ratio) || ratio < 0.1 || ratio > 0.9 || Math.abs(ratio * 100 - Math.round(ratio * 100)) > 1e-9) {
      throw new HttpError(400, "ratio must be between 0.10 and 0.90", { code: "compaction_ratio.invalid" });
    }
    this.ratio = { ...this.ratio, ratio };
    return { ...this.ratio };
  }

  private scheduleState: ScheduleSnapshot = { enabled: true, items: [] };
  async schedules(): Promise<ScheduleSnapshot> { return { ...this.scheduleState, items: [...this.scheduleState.items] }; }
  async deleteSchedule(id: string): Promise<void> {
    this.scheduleState = { ...this.scheduleState, items: this.scheduleState.items.filter((item) => item.id !== id) };
  }
  async clearSchedules(): Promise<void> { this.scheduleState = { ...this.scheduleState, items: [] }; }

  // The kernel refuses with a code, so the fixture does too — otherwise the
  // path that turns a code into a sentence is never exercised in development.
  private static readonly TYPES = ["image/png", "image/jpeg", "image/webp", "image/avif", "image/gif"];

  // An object URL stands in for the kernel's content-addressed one.
  async uploadWallpaper(blob: Blob): Promise<Appearance> {
    if (!blob.size) throw new HttpError(422, "the image is empty", { code: "wallpaper.empty" });
    if (!MockLook.TYPES.includes(blob.type)) {
      throw new HttpError(422, "unsupported image type", { code: "wallpaper.unsupported_type" });
    }
    this.look = {
      ...this.look,
      wallpaper: { url: URL.createObjectURL(blob), opacity: 0.5, dim: 0.55, focusX: 0.5, focusY: 0.5 },
    };
    return this.look;
  }

  async clearWallpaper(): Promise<void> {
    this.look = { ...this.look, wallpaper: undefined };
  }
}
