// Hand-written mirror of the API models in amplipi/models.py (the Status
// returned by GET /api). Keep in sync with that file.

export type Severity = "error" | "warning" | "info" | "success";

export interface SourceInfo {
  name: string;
  state: string; // paused, playing, stopped, unknown, loading
  type?: string | null;
  artist?: string | null;
  track?: string | null;
  album?: string | null;
  station?: string | null;
  img_url?: string | null;
  supported_cmds: string[];
  rating?: number | null;
  temporary?: string | null;
}

export interface Source {
  id: number;
  name: string;
  input: string;
  info?: SourceInfo | null;
}

export interface Zone {
  id: number;
  name: string;
  source_id: number;
  mute: boolean;
  vol: number;
  vol_f: number;
  vol_f_overflow: number;
  vol_min: number;
  vol_max: number;
  disabled: boolean;
}

export interface Group {
  id: number;
  name: string;
  source_id?: number | null;
  zones: number[];
  mute?: boolean | null;
  vol_delta?: number | null;
  vol_f?: number | null;
}

export interface Stream {
  id: number;
  name: string;
  type: string;
  user?: string | null;
  password?: string | null;
  station?: string | null;
  url?: string | null;
  logo?: string | null;
  freq?: string | null;
  client_id?: string | null;
  token?: string | null;
  server?: string | null;
  index?: number | null;
  disabled?: boolean | null;
  port?: number | null;
  browsable?: boolean | null;
  temporary?: boolean | null;
  has_pause?: boolean | null;
}

export interface PresetState {
  sources?: (Partial<Source> & { id: number })[] | null;
  zones?: (Partial<Zone> & { id: number })[] | null;
  groups?: (Partial<Group> & { id: number })[] | null;
}

export interface Command {
  stream_id: number;
  cmd: string;
}

export interface Preset {
  id: number;
  name: string;
  state?: PresetState | null;
  commands?: Command[] | null;
  last_used?: number | null;
}

export interface FirmwareInfo {
  version: string;
  git_hash: string;
  git_dirty: boolean;
}

export interface Alert {
  message: string;
  severity: Severity;
  hidden: boolean;
  timestamp: string;
}

export interface Info {
  version: string;
  config_file: string;
  mock_ctrl: boolean;
  mock_streams: boolean;
  is_streamer: boolean;
  online: boolean;
  latest_release: string;
  access_key: string;
  lms_mode: boolean;
  serial: string;
  expanders: string[];
  fw: FirmwareInfo[];
  stream_types_available: string[];
  extra_fields?: Record<string, unknown> | null;
  connected_drives: string[];
  global_alerts: Alert[];
  updater_url?: string;
}

export interface Status {
  version: number;
  sources: Source[];
  zones: Zone[];
  groups: Group[];
  streams: Stream[];
  presets: Preset[];
  info: Info;
}

export interface BrowsableItem {
  id: string;
  name: string;
  playable: boolean;
  parent: boolean;
  img?: string | null;
}
