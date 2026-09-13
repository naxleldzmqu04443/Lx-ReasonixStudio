export interface ScheduleEntry {
  id: string;
  prompt: string;
  kind: "after" | "at" | "every";
  createdAt: string;
  nextAt: string;
  afterSeconds?: number;
  everySeconds?: number;
}

export interface ScheduleSnapshot {
  enabled: boolean;
  items: ScheduleEntry[];
  error?: string;
}
