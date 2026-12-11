export interface User {
  id: number;
  username: string;
  role: number; // 0=admin, 1=user
  exp_time: number;
  flow_limit_bytes: number;
  in_flow: number;
  out_flow: number;
  flow_reset_day: number;
  max_forwards: number;
  status: number;
  created_at: string;
}

export interface NodeItem {
  id: number;
  name: string;
  secret: string;
  ip: string;
  server_ip: string;
  port_start: number;
  port_end: number;
  status: number;
  version: string;
  os: string;
  arch: string;
  kernel: string;
  engines_json: string;
  nftables_ready: boolean;
  tc_ready: boolean;
  ebpf_ready: boolean;
  mem_total_bytes: number;
  mem_used_bytes: number;
  uptime_seconds: number;
  last_seen_at: string | null;
}

export interface Tunnel {
  id: number;
  name: string;
  engine: 'auto' | 'nftables' | 'userspace' | 'ebpf';
  type: number; // 1=port forward, 2=TLS tunnel
  protocol: 'tcp' | 'udp' | 'both';
  flow_mode: number; // 1=single, 2=double
  traffic_ratio: number;
  in_node_id: number;
  out_node_id: number;
  listen_addr: string;
  interface_name: string;
  fec_enabled: boolean;
  fec_data_shards: number;
  fec_parity_shards: number;
  fec_encrypt?: boolean;
  mux?: boolean;
  out_port?: number;
  status: number;
}

export interface Forward {
  id: number;
  user_id: number;
  name: string;
  tunnel_id: number;
  in_port: number;
  out_port: number;
  remote_addr: string;
  engine?: '' | 'auto' | 'nftables' | 'userspace' | 'ebpf';
  status: number;
  in_flow: number;
  out_flow: number;
  in_bps?: number;
  out_bps?: number;
  active_conns?: number;
  created_at: string;
}

export interface UserNode {
  id: number;
  user_id: number;
  node_id: number;
  speed_limit_id: number;
  max_forwards: number;
  flow_limit_bytes: number;
  in_flow: number;
  out_flow: number;
  flow_reset_day: number;
  exp_time: number;
  status: number;
}

export interface SpeedLimit {
  id: number;
  name: string;
  speed_mbps: number;
  tunnel_id: number;
  status: number;
}

export interface TrafficPoint {
  hour?: string;
  bucket?: string;
  label: string;
  in_bytes: number;
  out_bytes: number;
}

export interface TopForwardItem {
  id: number;
  name: string;
  tunnel_type: number;
  in_bytes: number;
  out_bytes: number;
  in_bps: number;
  out_bps: number;
  share_pct: number;
}

export interface DashboardStats {
  total_nodes: number;
  online_nodes: number;
  total_tunnels: number;
  total_forwards: number;
  active_forwards: number;
  total_in_bytes: number;
  total_out_bytes: number;
  today_in_bytes: number;
  today_out_bytes: number;
  month_in_bytes: number;
  month_out_bytes: number;
  live_in_bps: number;
  live_out_bps: number;
  user_exp_time: number;
  user_max_forwards: number;
  user_flow_limit: number;
  user_in_flow: number;
  user_out_flow: number;
  traffic_series: TrafficPoint[];
  daily_series: TrafficPoint[];
  top_forwards: TopForwardItem[];
}

export interface TrafficStatsResponse {
  range: string;
  total_in: number;
  total_out: number;
  series: TrafficPoint[];
  top_forwards: TopForwardItem[];
}

export interface MonitorRuleStatus {
  id: number;
  name: string;
  in_port: number;
  protocol: string;
  in_bps: number;
  out_bps: number;
  active_conns: number;
}

export interface MonitorNodeItem {
  id: number;
  name: string;
  server_ip: string;
  status: number;
  os: string;
  arch: string;
  kernel: string;
  uptime_seconds: number;
  cpu_percent: number;
  mem_used_bytes: number;
  mem_total_bytes: number;
  disk_used_bytes: number;
  disk_total_bytes: number;
  load1: number;
  active_conns: number;
  net_rx_bps: number;
  net_tx_bps: number;
  fwd_in_bps: number;
  fwd_out_bps: number;
  history: number[];
  nftables_ready: boolean;
  tc_ready: boolean;
  rules: MonitorRuleStatus[];
}

export interface MonitorResponse {
  summary: {
    online_nodes: number;
    total_nodes: number;
    total_nic_rx_bps: number;
    total_nic_tx_bps: number;
    total_fwd_in_bps: number;
    total_fwd_out_bps: number;
    total_conns: number;
  };
  nodes: MonitorNodeItem[];
}

export interface Announcement {
  id: number;
  title: string;
  content: string;
  pinned: boolean;
  status: number;
  created_at: string;
}

export interface AuditLogItem {
  id: number;
  user_id: number;
  username: string;
  category: 'audit' | 'conn';
  action: string;
  target: string;
  detail: string;
  source_ip: string;
  created_at: string;
}

export interface RedeemCodeItem {
  id: number;
  code: string;
  name: string;
  flow_gb: number;
  days: number;
  max_forwards: number;
  tunnel_id: number;
  node_id: number;
  used_by: number;
  used_by_name: string;
  used_at: string | null;
  created_at: string;
}

export interface DiagnoseTargetResult {
  target: string;
  reachable: boolean;
  latency_ms: number;
  error?: string;
  segment?: 'entry_exit' | 'exit_target' | 'entry_target';
  label?: string;
  note?: string;
}

export interface DiagnoseResult {
  results: DiagnoseTargetResult[];
  checked_at: string;
}

export interface TraceHop {
  ttl: number;
  ip?: string;
  host?: string;
  asn?: string;
  org?: string;
  location?: string;
  latency_ms?: number;
  loss_pct?: number;
  timeout?: boolean;
}

export interface TracerouteResult {
  target: string;
  resolved_ip?: string;
  protocol?: string;
  port?: number;
  method: string;
  hops: TraceHop[];
  raw_output?: string;
  duration_ms: number;
  error?: string;
}
