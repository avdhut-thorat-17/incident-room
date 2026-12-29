import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import YAML from 'yaml';

export interface Expectations {
  freshness_s: {
    telemetry: { live: number; stale: number };
    person: { live: number; stale: number };
    video: { live: number; stale: number };
    viewer: { live: number; disconnected: number };
  };
  grace_s: number;
  delivery_s: number;
  map_tolerance_m: number;
  confirm_samples: number;
  sample_interval_ms: number;
  video_fps_delayed_below: number;
}

export function loadExpectations(customPath?: string): Expectations {
  const defaultPath = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', 'expectations.yaml');
  const raw = fs.readFileSync(customPath ?? defaultPath, 'utf8');
  return YAML.parse(raw) as Expectations;
}
