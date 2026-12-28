export interface LedgerEntry {
  time: number;
  actor: string;
  action: string;
  args: Record<string, unknown>;
}

/**
 * Action ledger: one of the three independent sources of truth (§3.1).
 * Records every user action and injected fault with monotonic wall timestamps.
 */
export class Ledger {
  private readonly entries: LedgerEntry[] = [];

  record(actor: string, action: string, args: Record<string, unknown> = {}, time: number = Date.now()): LedgerEntry {
    const entry: LedgerEntry = { time, actor, action, args };
    this.entries.push(entry);
    return entry;
  }

  all(): readonly LedgerEntry[] {
    return this.entries;
  }

  byAction(action: string): LedgerEntry[] {
    return this.entries.filter((e) => e.action === action);
  }

  byActor(actor: string): LedgerEntry[] {
    return this.entries.filter((e) => e.actor === actor);
  }

  excerpt(limit = 30): LedgerEntry[] {
    return this.entries.slice(-limit);
  }

  toJSON(): string {
    return JSON.stringify(this.entries, null, 2);
  }
}
