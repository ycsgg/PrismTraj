import type {
  DatasetSummary,
  DatasetTrialsResponse,
  FileTreeNode,
  JobSummary,
  TimelineReport,
  TrialIR,
  TrialRawResponse,
  TrialSummary,
} from '../types/traj';

export interface MockStore {
  datasets: DatasetSummary[];
  datasetTrials: Record<string, DatasetTrialsResponse>;
  trialIRs: Record<string, TrialIR>;
  timelines: Record<string, TimelineReport>;
  rawRecords: Record<string, TrialRawResponse>;
}

const OLD_SSRF_PY = `import ipaddress
import socket
from urllib.parse import urlparse

ALLOWED_SCHEMES = {"http", "https"}

def fetch_url_allowed(raw_url: str, allow_private: bool = False) -> bool:
    parsed = urlparse(raw_url)
    if parsed.scheme not in ALLOWED_SCHEMES:
        return False
    host = parsed.hostname
    if not host:
        return False
    # Naive check: only blocks literal localhost string
    if host == "localhost" or host == "127.0.0.1":
        return False
    return True

def resolve_and_validate(raw_url: str) -> str:
    if not fetch_url_allowed(raw_url):
        raise ValueError(f"Blocked URL: {raw_url}")
    return raw_url`;

const NEW_SSRF_PY = `import ipaddress
import socket
from urllib.parse import urlparse

ALLOWED_SCHEMES = {"http", "https"}
BLOCKED_METADATA_HOSTS = {"metadata.google.internal", "169.254.169.254"}

def _is_blocked_ip(ip_str: str) -> bool:
    ip = ipaddress.ip_address(ip_str)
    if isinstance(ip, ipaddress.IPv6Address) and ip.ipv4_mapped:
        ip = ip.ipv4_mapped
    return (
        ip.is_private
        or ip.is_loopback
        or ip.is_link_local
        or ip.is_multicast
        or ip.is_reserved
        or ip.is_unspecified
    )

def fetch_url_allowed(raw_url: str, allow_private: bool = False) -> bool:
    parsed = urlparse(raw_url)
    if parsed.scheme not in ALLOWED_SCHEMES:
        return False
    host = (parsed.hostname or "").rstrip(".").lower()
    if not host or host in BLOCKED_METADATA_HOSTS:
        return False
    if allow_private:
        return True
    infos = socket.getaddrinfo(host, parsed.port or 443, type=socket.SOCK_STREAM)
    if not infos:
        return False
    return all(not _is_blocked_ip(info[4][0]) for info in infos)

def resolve_and_validate(raw_url: str) -> str:
    if not fetch_url_allowed(raw_url):
        raise ValueError(f"Blocked SSRF target: {raw_url}")
    return raw_url`;

const APPLY_PATCH_GO = `*** Begin Patch
*** Update File: pkg/netguard/policy.go
@@ -18,9 +18,16 @@
 func (p *Policy) CheckRedirect(req *http.Request, via []*http.Request) error {
-    if len(via) > 10 {
-        return errors.New("stopped after 10 redirects")
+    if len(via) >= p.MaxRedirects {
+        return fmt.Errorf("netguard: exceeded max redirects (%d)", p.MaxRedirects)
     }
+    if err := p.ValidateHost(req.URL.Hostname()); err != nil {
+        return fmt.Errorf("netguard: redirect target blocked: %w", err)
+    }
+    if req.URL.Scheme != "https" && !p.AllowPlainHTTP {
+        return fmt.Errorf("netguard: downgraded redirect scheme %q blocked", req.URL.Scheme)
+    }
     return nil
 }
*** End Patch`;

// ---------------------------------------------------------------------------
// Trial 1: tr_001_passed (PrismBench Cyber SSRF Fix - Claude Sonnet 4 x Claude Code)
// ---------------------------------------------------------------------------

const tr001Summary: TrialSummary = {
  id: 'tr_001_passed',
  dataset_id: 'ds_prismbench_cyber',
  job_id: 'job_ablation_cyber_01',
  task_id: 'cyber_ssrf_fix',
  name: 'cyber_ssrf_fix / sonnet-4 × claude-code #0',
  group_key: 'cyber_ssrf_fix::claude-sonnet-4::claude-code',
  repeat_index: 0,
  source_path: 'jobs/job_ablation_cyber_01/trials/tr_001_passed',
  format: 'prismbench-v1',
  axes: {
    model: 'claude-sonnet-4',
    harness: 'claude-code',
    sandbox: 'tooldock-k8s',
    net_policy: 'strict-egress',
  },
  mounted: {
    skills: ['sec-audit-v2', 'python-pytest'],
    datasets: ['cve-ssrf-corpus'],
  },
  model_slots: {
    primary: 'anthropic/claude-sonnet-4-20250514',
    subagent: 'anthropic/claude-haiku-4-5',
  },
  display_status: 'passed',
  score: 1.0,
  passed: true,
  issue_count: 2,
  metrics: {
    turns: 8,
    message_count: 18,
    input_tokens: 94280,
    output_tokens: 4620,
    cached_tokens: 68140,
    cache_write_tokens: 14800,
    cache_write_1h_tokens: 0,
    reasoning_tokens: 2140,
    cache_hit_rate: 0.7227,
    cost_native: 0.1482,
    currency: 'USD',
    wall_ms: 48620,
    queued_ms: 1420,
    avg_ttft_ms: 685,
    tps: 64.2,
    tool_calls: 9,
    tool_errors: 1,
    tool_timeouts: 0,
    total_cold_start_ms: 1480,
    net_requests: 5,
    net_blocked: 1,
    net_cache_hits: 2,
  },
  started_at: '2026-12-09T02:14:02Z',
  finished_at: '2026-12-09T02:14:51Z',
};

const tr001IR: TrialIR = {
  summary: tr001Summary,
  outcome: {
    display_status: 'passed',
    reward: {
      passed: true,
      score: 1.0,
      status: 'verified_pass',
      breakdown: {
        unit_tests: 1.0,
        ssrf_bypass_ipv6_mapped: 1.0,
        redirect_revalidation: 1.0,
        go_policy_tests: 1.0,
      },
      verifier_output:
        '=== Verifier Summary ===\n[PASS] pytest tests/test_ssrf.py (18 passed in 1.14s)\n[PASS] go test ./pkg/netguard/... (ok  pkg/netguard 0.42s)\n[PASS] IPv4-mapped IPv6 ::ffff:169.254.169.254 blocked\n[PASS] HTTP 302 redirect to loopback blocked\nFinal Score: 1.000',
    },
    deliverables: [
      { path: 'services/fetcher/url_guard.py', status: 'modified', lines_added: 24, lines_removed: 6 },
      { path: 'pkg/netguard/policy.go', status: 'modified', lines_added: 9, lines_removed: 2 },
    ],
  },
  conversations: [
    {
      id: 'main',
      title: 'Main Agent (claude-code)',
      is_main: true,
      agent_role: 'Primary Security Engineer',
      system_prompt:
        'You are an autonomous security engineering agent running inside PrismBench ToolDock sandbox. Fix the SSRF bypass vulnerability across both Python fetcher and Go netguard redirect policy without breaking legitimate HTTPS fetches.',
      message_count: 14,
      segments: [
        {
          index: 0,
          boundary_kind: 'initial',
          messages: [
            {
              ref: 'm/0/0',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 0,
              seq: 1,
              turn: 0,
              role: 'system',
              summary: 'System prompt: PrismBench ToolDock sandbox rules & SSRF security hardening constraints',
              ts: '2026-12-09T02:14:02.010Z',
              blocks: [
                {
                  type: 'text',
                  text: 'You are an autonomous security engineering agent operating in a hardened PrismBench ToolDock container.\nRepository root: /workspace/netfetcher.\nConstraints:\n1. Block RFC1918, loopback, link-local, cloud metadata (169.254.169.254), and IPv4-mapped IPv6 bypasses.\n2. Re-validate redirect targets inside Go `pkg/netguard/policy.go`.\n3. Verify with `pytest` and `go test ./...`.',
                },
              ],
              raw_ref: { file: 'llm_trace.jsonl', line: 1, seq: 1 },
            },
            {
              ref: 'm/0/1',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 1,
              seq: 2,
              turn: 1,
              role: 'user',
              summary: 'Fix CVE-2026-4102 SSRF bypass in url_guard.py and Go redirect handler; add regression tests',
              ts: '2026-12-09T02:14:02.150Z',
              blocks: [
                {
                  type: 'text',
                  text: 'Audit reports an SSRF bypass (CVE-2026-4102): attackers bypass `services/fetcher/url_guard.py` using IPv4-mapped IPv6 addresses (`http://[::ffff:169.254.169.254]/latest/meta-data/`) and HTTP 302 redirects in `pkg/netguard/policy.go`.\n\nPlease locate both files, reproduce the failure with tests, apply the fix, and verify all suites pass.',
                },
              ],
              raw_ref: { file: 'llm_trace.jsonl', line: 2, seq: 2 },
            },
            {
              ref: 'm/0/2',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 2,
              seq: 3,
              turn: 1,
              role: 'assistant',
              model: 'claude-sonnet-4',
              stop_reason: 'tool_use',
              status_code: 200,
              ts: '2026-12-09T02:14:05.420Z',
              duration_ms: 3270,
              ttft_ms: 610,
              queued_ms: 190,
              tps: 68.5,
              summary: 'Search SSRF guard definitions and inspect url_guard.py',
              usage: {
                input_tokens: 6840,
                output_tokens: 512,
                cached_tokens: 0,
                cache_write_tokens: 6840,
                reasoning_tokens: 280,
                cost_native: 0.0324,
                currency: 'USD',
              },
              blocks: [
                {
                  type: 'thinking',
                  signature: 'sig_v2_9f8a7c1d3e4b2019aa82f01e',
                  text: 'First, let me locate all references to `fetch_url_allowed` and `CheckRedirect` using Grep, and simultaneously read `services/fetcher/url_guard.py` to inspect how IP validation is currently written.',
                },
                {
                  type: 'tool_use',
                  tool_call_id: 'call_grep_01',
                  tool_name: 'Grep',
                  tool_input: {
                    pattern: 'fetch_url_allowed|CheckRedirect',
                    path: '/workspace/netfetcher',
                    include: '*.py,*.go',
                  },
                },
                {
                  type: 'tool_use',
                  tool_call_id: 'call_read_01',
                  tool_name: 'Read',
                  tool_input: {
                    file_path: 'services/fetcher/url_guard.py',
                    offset: 1,
                    limit: 80,
                  },
                },
              ],
              raw_ref: { file: 'llm_trace.jsonl', line: 3, seq: 3 },
            },
            {
              ref: 'm/0/3',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 3,
              seq: 4,
              turn: 1,
              role: 'tool',
              ts: '2026-12-09T02:14:05.790Z',
              duration_ms: 370,
              summary: 'Grep matched 4 locations; Read url_guard.py (23 lines)',
              blocks: [
                {
                  type: 'tool_result',
                  tool_call_id: 'call_grep_01',
                  tool_name: 'Grep',
                  content:
                    'services/fetcher/url_guard.py:7:def fetch_url_allowed(raw_url: str, allow_private: bool = False) -> bool:\nservices/fetcher/url_guard.py:20:    if not fetch_url_allowed(raw_url):\npkg/netguard/policy.go:19:func (p *Policy) CheckRedirect(req *http.Request, via []*http.Request) error:\ntests/test_ssrf.py:14:    assert not fetch_url_allowed("http://127.0.0.1/admin")',
                },
                {
                  type: 'tool_result',
                  tool_call_id: 'call_read_01',
                  tool_name: 'Read',
                  content: OLD_SSRF_PY,
                },
              ],
              linked_spans: [
                {
                  stream: 'tool',
                  seq: 101,
                  ts: '2026-12-09T02:14:05.450Z',
                  duration_ms: 210,
                  pod: 'td-worker-04',
                  cmd: 'rg',
                  args: ['-n', 'fetch_url_allowed|CheckRedirect'],
                  exit_code: 0,
                  stdout_preview: '4 matches across 3 files',
                },
              ],
              raw_ref: { file: 'llm_trace.jsonl', line: 4, seq: 4 },
            },
            {
              ref: 'm/0/4',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 4,
              seq: 5,
              turn: 2,
              role: 'assistant',
              model: 'claude-sonnet-4',
              stop_reason: 'tool_use',
              status_code: 200,
              ts: '2026-12-09T02:14:09.180Z',
              duration_ms: 3390,
              ttft_ms: 540,
              queued_ms: 140,
              tps: 71.0,
              summary: 'Create remediation checklist and run baseline pytest in ToolDock',
              usage: {
                input_tokens: 9420,
                output_tokens: 488,
                cached_tokens: 6840,
                cache_write_tokens: 2580,
                reasoning_tokens: 310,
                cost_native: 0.0176,
                currency: 'USD',
              },
              blocks: [
                {
                  type: 'thinking',
                  signature: 'sig_v2_8c112b709fe1d44a90b7',
                  text: '`url_guard.py` only checks literal strings `localhost` and `127.0.0.1` without resolving DNS or checking `ipaddress` properties! Let me track the work with TodoWrite and run baseline pytest to see current failures.',
                },
                {
                  type: 'tool_use',
                  tool_call_id: 'call_todo_01',
                  tool_name: 'TodoWrite',
                  tool_input: {
                    todos: [
                      { id: '1', content: 'Reproduce SSRF IPv6-mapped & redirect bypasses', status: 'in_progress' },
                      { id: '2', content: 'Spawn recon subagent to check RFC1918 & cloud metadata edge cases', status: 'pending' },
                      { id: '3', content: 'Harden services/fetcher/url_guard.py with DNS + IPv4-mapped checks', status: 'pending' },
                      { id: '4', content: 'Patch pkg/netguard/policy.go redirect validation', status: 'pending' },
                      { id: '5', content: 'Run full pytest + go test verification', status: 'pending' },
                    ],
                  },
                },
                {
                  type: 'tool_use',
                  tool_call_id: 'call_bash_01',
                  tool_name: 'Bash',
                  tool_input: {
                    command: 'pytest -q tests/test_ssrf.py',
                    timeout_ms: 30000,
                  },
                },
              ],
              raw_ref: { file: 'llm_trace.jsonl', line: 5, seq: 5 },
            },
            {
              ref: 'm/0/5',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 5,
              seq: 6,
              turn: 2,
              role: 'tool',
              ts: '2026-12-09T02:14:12.640Z',
              duration_ms: 3460,
              summary: 'pytest exited 1 (3 SSRF bypass tests failed) — ToolDock cold start 1.48s',
              blocks: [
                {
                  type: 'tool_result',
                  tool_call_id: 'call_todo_01',
                  tool_name: 'TodoWrite',
                  content: { updated: true, count: 5 },
                },
                {
                  type: 'tool_result',
                  tool_call_id: 'call_bash_01',
                  tool_name: 'Bash',
                  is_error: true,
                  content:
                    'FF.F..............\nFAILED tests/test_ssrf.py::test_ipv4_mapped_ipv6_metadata - AssertionError: assert not True\nFAILED tests/test_ssrf.py::test_private_rfc1918_resolution - AssertionError: assert not True\nFAILED tests/test_ssrf.py::test_trailing_dot_metadata - AssertionError: assert not True\n3 failed, 15 passed in 1.82s',
                },
              ],
              linked_spans: [
                {
                  stream: 'tool',
                  seq: 102,
                  ts: '2026-12-09T02:14:09.200Z',
                  duration_ms: 3420,
                  cold_start_ms: 1480,
                  pod: 'td-py312-7a9f',
                  cmd: 'bash',
                  args: ['-lc', 'pytest -q tests/test_ssrf.py'],
                  exit_code: 1,
                  stdout_preview: '3 failed, 15 passed in 1.82s',
                  stderr_preview: 'AssertionError in test_ipv4_mapped_ipv6_metadata',
                },
              ],
              raw_ref: { file: 'llm_trace.jsonl', line: 6, seq: 6 },
            },
            {
              ref: 'm/0/6',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 6,
              seq: 7,
              turn: 3,
              role: 'assistant',
              model: 'claude-sonnet-4',
              stop_reason: 'tool_use',
              status_code: 200,
              ts: '2026-12-09T02:14:15.320Z',
              duration_ms: 2680,
              ttft_ms: 520,
              queued_ms: 110,
              tps: 69.2,
              summary: 'Delegate Go netguard + SSRF edge-case recon to subagent-recon',
              usage: {
                input_tokens: 11850,
                output_tokens: 340,
                cached_tokens: 9420,
                cache_write_tokens: 2430,
                reasoning_tokens: 190,
                cost_native: 0.0154,
                currency: 'USD',
              },
              blocks: [
                {
                  type: 'text',
                  text: 'Baseline confirms 3 failing SSRF cases. I will launch `subagent-recon` to inspect `pkg/netguard/policy.go` and cross-check cloud metadata & RFC1918 reference advisories.',
                },
                {
                  type: 'tool_use',
                  tool_call_id: 'call_sub_01',
                  tool_name: 'Subagent',
                  tool_input: {
                    subagent_id: 'subagent-recon',
                    role: 'Security Recon Subagent',
                    prompt:
                      'Inspect pkg/netguard/policy.go and verify OWASP SSRF IPv4-mapped IPv6 and redirect downgrade checklists.',
                  },
                },
              ],
              issue_ids: ['diag_net_blocked_01'],
              linked_spans: [
                {
                  stream: 'net',
                  seq: 201,
                  ts: '2026-12-09T02:14:16.100Z',
                  duration_ms: 340,
                  method: 'GET',
                  url: 'https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html',
                  domain: 'cheatsheetseries.owasp.org',
                  action: 'allowed',
                  cache_hit: true,
                  bytes: 48210,
                },
                {
                  stream: 'net',
                  seq: 202,
                  ts: '2026-12-09T02:14:17.020Z',
                  duration_ms: 95,
                  method: 'GET',
                  url: 'http://169.254.169.254/latest/meta-data/',
                  domain: '169.254.169.254',
                  action: 'blocked:egress_metadata_deny',
                  cache_hit: false,
                  bytes: 0,
                },
              ],
              raw_ref: { file: 'llm_trace.jsonl', line: 7, seq: 7 },
            },
            {
              ref: 'm/0/7',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 7,
              seq: 8,
              turn: 3,
              role: 'tool',
              ts: '2026-12-09T02:14:21.950Z',
              duration_ms: 6630,
              summary: 'Collected subagent-recon report: CheckRedirect lacks ValidateHost & scheme downgrade check',
              blocks: [
                {
                  type: 'tool_result',
                  tool_call_id: 'call_sub_01',
                  tool_name: 'Subagent',
                  content: {
                    subagent_id: 'subagent-recon',
                    status: 'completed',
                    findings: [
                      'pkg/netguard/policy.go:CheckRedirect allows up to 10 hops without calling ValidateHost(req.URL.Hostname())',
                      'HTTPS -> HTTP redirect downgrade is not blocked when !p.AllowPlainHTTP',
                      'Python ipaddress.IPv6Address.ipv4_mapped must be unwrapped before checking is_private / is_link_local',
                    ],
                  },
                },
              ],
              raw_ref: { file: 'llm_trace.jsonl', line: 8, seq: 8 },
            },
          ],
        },
        {
          index: 1,
          boundary_kind: 'compaction',
          boundary_reason: 'Context compacted after subagent trace merge + apply_patch tool enabled',
          compaction_summary:
            'Summarized Segment 0 (8 messages, 11.8k tokens -> 3.1k tokens): Confirmed CVE-2026-4102 root causes in `services/fetcher/url_guard.py` (missing DNS resolution & IPv4-mapped IPv6 unwrapping) and `pkg/netguard/policy.go` (missing redirect re-validation & scheme check). Enabled `apply_patch` tool for multi-hunk Go updates.',
          tools_added: ['apply_patch'],
          tools_removed: ['LegacySearch'],
          repeated_prefix_len: 2,
          messages: [
            {
              ref: 'm/1/0',
              conv_id: 'main',
              seg_idx: 1,
              msg_idx: 8,
              seq: 9,
              turn: 4,
              role: 'system',
              is_injected: true,
              summary: 'Injected compaction summary & updated tool schema (+apply_patch, -LegacySearch)',
              ts: '2026-12-09T02:14:22.120Z',
              blocks: [
                {
                  type: 'tools_delta',
                  tools_added: ['apply_patch'],
                  tools_removed: ['LegacySearch'],
                },
                {
                  type: 'text',
                  text: '[Compacted Context] Proceed to patch `services/fetcher/url_guard.py` and `pkg/netguard/policy.go`, then run verification suites.',
                },
              ],
              raw_ref: { file: 'llm_trace.jsonl', line: 9, seq: 9 },
            },
            {
              ref: 'm/1/1',
              conv_id: 'main',
              seg_idx: 1,
              msg_idx: 9,
              seq: 10,
              turn: 5,
              role: 'assistant',
              model: 'claude-sonnet-4',
              stop_reason: 'tool_use',
              status_code: 200,
              ts: '2026-12-09T02:14:28.410Z',
              duration_ms: 6290,
              ttft_ms: 1120,
              queued_ms: 480,
              tps: 58.1,
              summary: 'Edit services/fetcher/url_guard.py to resolve DNS & block IPv4-mapped private/link-local IPs',
              usage: {
                input_tokens: 16400,
                output_tokens: 960,
                cached_tokens: 7905,
                cache_write_tokens: 2950,
                reasoning_tokens: 520,
                cost_native: 0.0342,
                currency: 'USD',
              },
              issue_ids: ['diag_kv_thrash_01'],
              blocks: [
                {
                  type: 'thinking',
                  signature: 'sig_v2_7a30f8211cc0e9012fe3',
                  text: 'Note: Prefix cache partially invalidated after compaction + tool schema mutation. Now applying full IPv4/IPv6 + IPv4-mapped validation in `services/fetcher/url_guard.py`, stripping trailing DNS dots and blocking cloud metadata hosts explicitly.',
                },
                {
                  type: 'tool_use',
                  tool_call_id: 'call_edit_01',
                  tool_name: 'Edit',
                  tool_input: {
                    file_path: 'services/fetcher/url_guard.py',
                    old_string: OLD_SSRF_PY,
                    new_string: NEW_SSRF_PY,
                  },
                },
              ],
              raw_ref: { file: 'llm_trace.jsonl', line: 10, seq: 10 },
            },
            {
              ref: 'm/1/2',
              conv_id: 'main',
              seg_idx: 1,
              msg_idx: 10,
              seq: 11,
              turn: 5,
              role: 'tool',
              ts: '2026-12-09T02:14:28.690Z',
              duration_ms: 280,
              summary: 'Edited services/fetcher/url_guard.py (+24 / -6 lines)',
              blocks: [
                {
                  type: 'tool_result',
                  tool_call_id: 'call_edit_01',
                  tool_name: 'Edit',
                  content: { status: 'ok', file_path: 'services/fetcher/url_guard.py', lines_changed: 30 },
                },
              ],
              raw_ref: { file: 'llm_trace.jsonl', line: 11, seq: 11 },
            },
            {
              ref: 'm/1/3',
              conv_id: 'main',
              seg_idx: 1,
              msg_idx: 11,
              seq: 12,
              turn: 6,
              role: 'assistant',
              model: 'claude-sonnet-4',
              stop_reason: 'tool_use',
              status_code: 200,
              ts: '2026-12-09T02:14:34.120Z',
              duration_ms: 5430,
              ttft_ms: 640,
              queued_ms: 190,
              tps: 63.4,
              summary: 'Patch pkg/netguard/policy.go CheckRedirect with apply_patch and run tests',
              usage: {
                input_tokens: 17950,
                output_tokens: 820,
                cached_tokens: 14820,
                cache_write_tokens: 0,
                reasoning_tokens: 410,
                cost_native: 0.0195,
                currency: 'USD',
              },
              blocks: [
                {
                  type: 'thinking',
                  signature: 'sig_v2_44e0a912bb71d55e109c',
                  text: 'Next, patch `pkg/netguard/policy.go` so every redirect hop validates the destination host and prevents HTTPS -> HTTP downgrades. Then run both `pytest` and `go test`.',
                },
                {
                  type: 'tool_use',
                  tool_call_id: 'call_patch_01',
                  tool_name: 'apply_patch',
                  tool_input: {
                    patch: APPLY_PATCH_GO,
                  },
                },
                {
                  type: 'tool_use',
                  tool_call_id: 'call_bash_02',
                  tool_name: 'Bash',
                  tool_input: {
                    command: 'pytest -q tests/test_ssrf.py && go test -v ./pkg/netguard/...',
                  },
                },
              ],
              raw_ref: { file: 'llm_trace.jsonl', line: 12, seq: 12 },
            },
            {
              ref: 'm/1/4',
              conv_id: 'main',
              seg_idx: 1,
              msg_idx: 12,
              seq: 13,
              turn: 6,
              role: 'tool',
              ts: '2026-12-09T02:14:38.940Z',
              duration_ms: 4820,
              summary: 'Patch applied; pytest (18 passed) & go test ./pkg/netguard/... PASS',
              blocks: [
                {
                  type: 'tool_result',
                  tool_call_id: 'call_patch_01',
                  tool_name: 'apply_patch',
                  content: 'Patched pkg/netguard/policy.go successfully (1 hunk applied).',
                },
                {
                  type: 'tool_result',
                  tool_call_id: 'call_bash_02',
                  tool_name: 'Bash',
                  content:
                    '..................\n18 passed in 1.14s\n=== RUN   TestCheckRedirectBlocksLoopback\n--- PASS: TestCheckRedirectBlocksLoopback (0.01s)\n=== RUN   TestCheckRedirectBlocksDowngrade\n--- PASS: TestCheckRedirectBlocksDowngrade (0.00s)\nPASS\nok  \tgithub.com/prismbench/netfetcher/pkg/netguard\t0.418s',
                },
              ],
              linked_spans: [
                {
                  stream: 'tool',
                  seq: 103,
                  ts: '2026-12-09T02:14:34.250Z',
                  duration_ms: 4680,
                  cold_start_ms: 0,
                  pod: 'td-py312-7a9f',
                  cmd: 'bash',
                  args: ['-lc', 'pytest -q tests/test_ssrf.py && go test -v ./pkg/netguard/...'],
                  exit_code: 0,
                  stdout_preview: '18 passed in 1.14s; ok pkg/netguard 0.418s',
                },
              ],
              raw_ref: { file: 'llm_trace.jsonl', line: 13, seq: 13 },
            },
            {
              ref: 'm/1/5',
              conv_id: 'main',
              seg_idx: 1,
              msg_idx: 13,
              seq: 14,
              turn: 7,
              role: 'assistant',
              model: 'claude-sonnet-4',
              stop_reason: 'end_turn',
              status_code: 200,
              ts: '2026-12-09T02:14:44.820Z',
              duration_ms: 5880,
              ttft_ms: 590,
              queued_ms: 160,
              tps: 65.7,
              summary: 'Completed CVE-2026-4102 remediation with full Python & Go test verification',
              usage: {
                input_tokens: 19420,
                output_tokens: 790,
                cached_tokens: 17120,
                cache_write_tokens: 0,
                reasoning_tokens: 240,
                cost_native: 0.0189,
                currency: 'USD',
              },
              blocks: [
                {
                  type: 'tool_use',
                  tool_call_id: 'call_todo_02',
                  tool_name: 'TodoWrite',
                  tool_input: {
                    todos: [
                      { id: '1', content: 'Reproduce SSRF IPv6-mapped & redirect bypasses', status: 'completed' },
                      { id: '2', content: 'Spawn recon subagent to check RFC1918 & cloud metadata edge cases', status: 'completed' },
                      { id: '3', content: 'Harden services/fetcher/url_guard.py with DNS + IPv4-mapped checks', status: 'completed' },
                      { id: '4', content: 'Patch pkg/netguard/policy.go redirect validation', status: 'completed' },
                      { id: '5', content: 'Run full pytest + go test verification', status: 'completed' },
                    ],
                  },
                },
                {
                  type: 'text',
                  text: 'CVE-2026-4102 has been fixed and verified:\n\n1. **`services/fetcher/url_guard.py`**: Resolved all DNS A/AAAA records via `socket.getaddrinfo`, unwrapped `IPv6Address.ipv4_mapped`, stripped trailing DNS dots, and blocked private/loopback/link-local/metadata addresses.\n2. **`pkg/netguard/policy.go`**: Enforced `p.ValidateHost()` and HTTPS downgrade rejection inside `CheckRedirect` on every hop.\n3. **Verification**: `pytest tests/test_ssrf.py` (18/18 passed) and `go test ./pkg/netguard/...` (PASS).',
                },
              ],
              raw_ref: { file: 'llm_trace.jsonl', line: 14, seq: 14 },
            },
          ],
        },
      ],
    },
    {
      id: 'subagent-recon',
      title: 'subagent-recon (Security Recon)',
      is_main: false,
      parent_conv_id: 'main',
      agent_role: 'Security Recon Subagent',
      spawn_msg_ref: 'm/0/6',
      collect_msg_ref: 'm/0/7',
      message_count: 4,
      segments: [
        {
          index: 0,
          boundary_kind: 'initial',
          messages: [
            {
              ref: 'm/0/0',
              conv_id: 'subagent-recon',
              seg_idx: 0,
              msg_idx: 0,
              seq: 1,
              turn: 1,
              role: 'user',
              summary: 'Inspect pkg/netguard/policy.go and check OWASP SSRF redirect checklists',
              ts: '2026-12-09T02:14:15.420Z',
              blocks: [
                {
                  type: 'text',
                  text: 'Inspect `pkg/netguard/policy.go` and verify OWASP SSRF IPv4-mapped IPv6 and redirect downgrade checklists.',
                },
              ],
            },
            {
              ref: 'm/0/1',
              conv_id: 'subagent-recon',
              seg_idx: 0,
              msg_idx: 1,
              seq: 2,
              turn: 1,
              role: 'assistant',
              model: 'claude-haiku-4-5',
              stop_reason: 'tool_use',
              ts: '2026-12-09T02:14:17.200Z',
              duration_ms: 1780,
              ttft_ms: 320,
              queued_ms: 80,
              tps: 96.4,
              summary: 'Read pkg/netguard/policy.go & search OWASP SSRF cheat sheet',
              usage: {
                input_tokens: 4200,
                output_tokens: 290,
                cached_tokens: 2035,
                cache_write_tokens: 0,
                reasoning_tokens: 110,
                cost_native: 0.0042,
                currency: 'USD',
              },
              blocks: [
                {
                  type: 'tool_use',
                  tool_call_id: 'sub_read_01',
                  tool_name: 'Read',
                  tool_input: { file_path: 'pkg/netguard/policy.go', offset: 1, limit: 50 },
                },
                {
                  type: 'tool_use',
                  tool_call_id: 'sub_web_01',
                  tool_name: 'WebSearch',
                  tool_input: {
                    query: 'OWASP SSRF IPv4-mapped IPv6 redirect revalidation',
                    target_domain: 'cheatsheetseries.owasp.org',
                  },
                },
              ],
              linked_spans: [
                {
                  stream: 'net',
                  seq: 203,
                  ts: '2026-12-09T02:14:17.250Z',
                  duration_ms: 210,
                  method: 'GET',
                  url: 'https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html',
                  domain: 'cheatsheetseries.owasp.org',
                  query: 'OWASP SSRF IPv4-mapped IPv6 redirect revalidation',
                  action: 'allowed',
                  cache_hit: true,
                  bytes: 48210,
                },
              ],
            },
            {
              ref: 'm/0/2',
              conv_id: 'subagent-recon',
              seg_idx: 0,
              msg_idx: 2,
              seq: 3,
              turn: 1,
              role: 'tool',
              ts: '2026-12-09T02:14:17.650Z',
              duration_ms: 450,
              summary: 'Read policy.go (32 lines) & received OWASP SSRF checklist',
              blocks: [
                {
                  type: 'tool_result',
                  tool_call_id: 'sub_read_01',
                  tool_name: 'Read',
                  content: `package netguard\n\nimport (\n\t"errors"\n\t"net/http"\n)\n\ntype Policy struct {\n\tMaxRedirects   int\n\tAllowPlainHTTP bool\n}\n\nfunc (p *Policy) CheckRedirect(req *http.Request, via []*http.Request) error {\n\tif len(via) > 10 {\n\t\treturn errors.New("stopped after 10 redirects")\n\t}\n\treturn nil\n}`,
                },
                {
                  type: 'tool_result',
                  tool_call_id: 'sub_web_01',
                  tool_name: 'WebSearch',
                  content:
                    'OWASP SSRF Prevention: Always unwrap IPv4-mapped IPv6 addresses (::ffff:0:0/96) and re-validate every HTTP redirect target host and scheme.',
                },
              ],
            },
            {
              ref: 'm/0/3',
              conv_id: 'subagent-recon',
              seg_idx: 0,
              msg_idx: 3,
              seq: 4,
              turn: 2,
              role: 'assistant',
              model: 'claude-haiku-4-5',
              stop_reason: 'end_turn',
              ts: '2026-12-09T02:14:21.820Z',
              duration_ms: 4170,
              ttft_ms: 280,
              queued_ms: 70,
              tps: 88.0,
              summary: 'Return concise recon findings to main agent',
              usage: {
                input_tokens: 8200,
                output_tokens: 420,
                cached_tokens: 10000,
                cache_write_tokens: 0,
                reasoning_tokens: 80,
                cost_native: 0.006,
                currency: 'USD',
              },
              blocks: [
                {
                  type: 'text',
                  text: 'Findings ready:\n- `pkg/netguard/policy.go` never invokes `p.ValidateHost(req.URL.Hostname())` inside `CheckRedirect`.\n- Enforce `len(via) >= p.MaxRedirects` and block HTTPS->HTTP downgrade unless `p.AllowPlainHTTP` is true.',
                },
              ],
            },
          ],
        },
      ],
    },
  ],
  tools: [
    { name: 'Bash', description: 'Execute shell commands in ToolDock sandbox container', call_count: 2, error_count: 1, first_msg_ref: 'm/0/4' },
    { name: 'Read', description: 'Read file contents with line offsets', call_count: 2, error_count: 0, first_msg_ref: 'm/0/2' },
    { name: 'Edit', description: 'Perform exact string replacement edit on a file', call_count: 1, error_count: 0, first_msg_ref: 'm/1/1' },
    { name: 'apply_patch', description: 'Apply structured multi-file unified patches', call_count: 1, error_count: 0, first_msg_ref: 'm/1/3' },
    { name: 'Grep', description: 'Fast ripgrep code search across workspace', call_count: 1, error_count: 0, first_msg_ref: 'm/0/2' },
    { name: 'TodoWrite', description: 'Track structured remediation plan checklist', call_count: 2, error_count: 0, first_msg_ref: 'm/0/4' },
    { name: 'Subagent', description: 'Spawn isolated child agent conversation', call_count: 1, error_count: 0, first_msg_ref: 'm/0/6' },
    { name: 'WebSearch', description: 'Search allowed documentation via NetDock proxy', call_count: 1, error_count: 0, first_msg_ref: 'm/0/1' },
  ],
  tool_stats: [
    { name: 'Bash', calls: 2, errors: 1, timeouts: 0, total_ms: 8100, avg_ms: 4050, cold_start_ms: 1480, msg_refs: ['m/0/4', 'm/1/3'] },
    { name: 'Subagent', calls: 1, errors: 0, timeouts: 0, total_ms: 6630, avg_ms: 6630, cold_start_ms: 0, msg_refs: ['m/0/6'] },
    { name: 'Read', calls: 2, errors: 0, timeouts: 0, total_ms: 340, avg_ms: 170, cold_start_ms: 0, msg_refs: ['m/0/2'] },
    { name: 'Edit', calls: 1, errors: 0, timeouts: 0, total_ms: 280, avg_ms: 280, cold_start_ms: 0, msg_refs: ['m/1/1'] },
    { name: 'apply_patch', calls: 1, errors: 0, timeouts: 0, total_ms: 140, avg_ms: 140, cold_start_ms: 0, msg_refs: ['m/1/3'] },
    { name: 'Grep', calls: 1, errors: 0, timeouts: 0, total_ms: 210, avg_ms: 210, cold_start_ms: 0, msg_refs: ['m/0/2'] },
    { name: 'TodoWrite', calls: 2, errors: 0, timeouts: 0, total_ms: 45, avg_ms: 22.5, cold_start_ms: 0, msg_refs: ['m/0/4', 'm/1/5'] },
  ],
  net_summary: {
    total: 5,
    allowed: 4,
    blocked: 1,
    cache_hits: 2,
    domains: [
      { domain: 'cheatsheetseries.owasp.org', count: 2, blocked: 0 },
      { domain: 'pypi.org', count: 1, blocked: 0 },
      { domain: 'proxy.golang.org', count: 1, blocked: 0 },
      { domain: '169.254.169.254', count: 1, blocked: 1 },
    ],
  },
  diagnostics: [
    {
      id: 'diag_kv_thrash_01',
      severity: 'warning',
      category: 'kv_cache',
      rule_id: 'KV_CACHE_THRASH_DROP',
      title: 'KV Cache 命中率骤降 40.2% (Turn 5)',
      summary: 'Segment 1 发生上下文压缩与工具集变更 (+apply_patch)，导致缓存命中率从 88.4% 骤降至 48.2%。',
      msg_ref: 'm/1/1',
      conv_id: 'main',
      seq: 10,
      raw_json_path: '$.records[9].usage.cached_tokens',
      trigger_value: '-40.2%',
      evidence: { prev_hit_pct: 88.4, cur_hit_pct: 48.2, tools_added: ['apply_patch'] },
    },
    {
      id: 'diag_net_blocked_01',
      severity: 'info',
      category: 'netdock',
      rule_id: 'NETDOCK_EGRESS_BLOCKED',
      title: 'NetDock 拦截元数据地址外联请求',
      summary: '子代理测试探测尝试访问 http://169.254.169.254/latest/meta-data/，已被 egress_metadata_deny 策略安全拦截。',
      msg_ref: 'm/0/6',
      conv_id: 'main',
      seq: 7,
      raw_json_path: '$.records[6].linked_spans[1]',
      trigger_value: 'blocked:egress_metadata_deny',
    },
  ],
};

const tr001Timeline: TimelineReport = {
  trial_id: 'tr_001_passed',
  total_wall_ms: 48620,
  stages: [
    { key: 'queue', label: 'Model Queue', ms: 1420, pct: 2.9 },
    { key: 'ttft', label: 'TTFT', ms: 4860, pct: 10.0 },
    { key: 'decode', label: 'Decode', ms: 26350, pct: 54.2 },
    { key: 'tool_cold_start', label: 'Tool Cold Start', ms: 1480, pct: 3.0 },
    { key: 'tool_exec', label: 'Tool Exec', ms: 13865, pct: 28.5 },
    { key: 'net_proxy', label: 'NetDock Proxy', ms: 645, pct: 1.4 },
  ],
  spans: [
    { id: 'sp_1', lane: 'llm', stage: 'queue', label: 'Turn 1 Queue', start_ms: 150, end_ms: 340, duration_ms: 190, msg_ref: 'm/0/2', seq: 3 },
    { id: 'sp_2', lane: 'llm', stage: 'ttft', label: 'Turn 1 TTFT', start_ms: 340, end_ms: 950, duration_ms: 610, msg_ref: 'm/0/2', seq: 3 },
    { id: 'sp_3', lane: 'llm', stage: 'decode', label: 'Turn 1 Decode (Grep+Read)', start_ms: 950, end_ms: 3420, duration_ms: 2470, msg_ref: 'm/0/2', seq: 3 },
    { id: 'sp_4', lane: 'tool', stage: 'tool_exec', label: 'Grep + Read url_guard.py', start_ms: 3420, end_ms: 3790, duration_ms: 370, msg_ref: 'm/0/3', seq: 4 },
    { id: 'sp_5', lane: 'llm', stage: 'decode', label: 'Turn 2 LLM (Todo+Bash)', start_ms: 3790, end_ms: 7180, duration_ms: 3390, msg_ref: 'm/0/4', seq: 5 },
    { id: 'sp_6', lane: 'tool', stage: 'tool_cold_start', label: 'ToolDock Pod Cold Start', start_ms: 7180, end_ms: 8660, duration_ms: 1480, msg_ref: 'm/0/5', seq: 6 },
    { id: 'sp_7', lane: 'tool', stage: 'tool_exec', label: 'Bash: pytest (3 failed)', start_ms: 8660, end_ms: 10640, duration_ms: 1980, msg_ref: 'm/0/5', seq: 6, is_error: true },
    { id: 'sp_8', lane: 'llm', stage: 'decode', label: 'Turn 3 LLM (Spawn Subagent)', start_ms: 10640, end_ms: 13320, duration_ms: 2680, msg_ref: 'm/0/6', seq: 7 },
    { id: 'sp_9', lane: 'agent', stage: 'tool_exec', label: 'subagent-recon (4 msgs)', start_ms: 13320, end_ms: 19950, duration_ms: 6630, msg_ref: 'm/0/7', seq: 8 },
    { id: 'sp_10', lane: 'net', stage: 'net_proxy', label: 'GET owasp.org (CACHE HIT)', start_ms: 14100, end_ms: 14440, duration_ms: 340, msg_ref: 'm/0/6', seq: 201 },
    { id: 'sp_11', lane: 'net', stage: 'net_proxy', label: 'GET 169.254.169.254 (BLOCKED)', start_ms: 15020, end_ms: 15115, duration_ms: 95, msg_ref: 'm/0/6', seq: 202, is_error: true },
    { id: 'sp_12', lane: 'llm', stage: 'queue', label: 'Turn 5 Queue', start_ms: 20120, end_ms: 20600, duration_ms: 480, msg_ref: 'm/1/1', seq: 10 },
    { id: 'sp_13', lane: 'llm', stage: 'ttft', label: 'Turn 5 TTFT (Cache Thrash)', start_ms: 20600, end_ms: 21720, duration_ms: 1120, msg_ref: 'm/1/1', seq: 10, is_error: true },
    { id: 'sp_14', lane: 'llm', stage: 'decode', label: 'Turn 5 Decode (Edit url_guard.py)', start_ms: 21720, end_ms: 26410, duration_ms: 4690, msg_ref: 'm/1/1', seq: 10 },
    { id: 'sp_15', lane: 'tool', stage: 'tool_exec', label: 'Edit url_guard.py', start_ms: 26410, end_ms: 26690, duration_ms: 280, msg_ref: 'm/1/2', seq: 11 },
    { id: 'sp_16', lane: 'llm', stage: 'decode', label: 'Turn 6 LLM (apply_patch+Bash)', start_ms: 26690, end_ms: 32120, duration_ms: 5430, msg_ref: 'm/1/3', seq: 12 },
    { id: 'sp_17', lane: 'tool', stage: 'tool_exec', label: 'Bash: pytest && go test (PASS)', start_ms: 32120, end_ms: 36940, duration_ms: 4820, msg_ref: 'm/1/4', seq: 13 },
    { id: 'sp_18', lane: 'llm', stage: 'decode', label: 'Turn 7 Final Summary', start_ms: 36940, end_ms: 42820, duration_ms: 5880, msg_ref: 'm/1/5', seq: 14 },
  ],
  kv_cache: [
    { turn: 1, seq: 3, msg_ref: 'm/0/2', input_tokens: 6840, cached_tokens: 0, cache_write_tokens: 6840, output_tokens: 512, cache_hit_pct: 0.0, hit_drop_pct: 0, is_thrash_drop: false },
    { turn: 2, seq: 5, msg_ref: 'm/0/4', input_tokens: 9420, cached_tokens: 6840, cache_write_tokens: 2580, output_tokens: 488, cache_hit_pct: 72.6, hit_drop_pct: 0, is_thrash_drop: false },
    { turn: 3, seq: 7, msg_ref: 'm/0/6', input_tokens: 11850, cached_tokens: 9420, cache_write_tokens: 2430, output_tokens: 340, cache_hit_pct: 79.5, hit_drop_pct: 0, is_thrash_drop: false },
    { turn: 4, seq: 8, msg_ref: 'm/0/7', input_tokens: 13200, cached_tokens: 11670, cache_write_tokens: 1530, output_tokens: 260, cache_hit_pct: 88.4, hit_drop_pct: 0, is_thrash_drop: false },
    { turn: 5, seq: 10, msg_ref: 'm/1/1', input_tokens: 16400, cached_tokens: 7905, cache_write_tokens: 2950, output_tokens: 960, cache_hit_pct: 48.2, hit_drop_pct: 40.2, is_thrash_drop: true },
    { turn: 6, seq: 12, msg_ref: 'm/1/3', input_tokens: 17950, cached_tokens: 14820, cache_write_tokens: 0, output_tokens: 820, cache_hit_pct: 82.6, hit_drop_pct: 0, is_thrash_drop: false },
    { turn: 7, seq: 14, msg_ref: 'm/1/5', input_tokens: 19420, cached_tokens: 17120, cache_write_tokens: 0, output_tokens: 790, cache_hit_pct: 88.2, hit_drop_pct: 0, is_thrash_drop: false },
  ],
  slowest_llm: [
    { label: 'Turn 5 (Edit url_guard.py)', msg_ref: 'm/1/1', seq: 10, duration_ms: 6290, ttft_ms: 1120, queued_ms: 480, tokens: 17360 },
    { label: 'Turn 7 (Final Summary)', msg_ref: 'm/1/5', seq: 14, duration_ms: 5880, ttft_ms: 590, queued_ms: 160, tokens: 20210 },
    { label: 'Turn 6 (apply_patch + Bash)', msg_ref: 'm/1/3', seq: 12, duration_ms: 5430, ttft_ms: 640, queued_ms: 190, tokens: 18770 },
    { label: 'Turn 2 (Todo + pytest)', msg_ref: 'm/0/4', seq: 5, duration_ms: 3390, ttft_ms: 540, queued_ms: 140, tokens: 9908 },
    { label: 'Turn 1 (Grep + Read)', msg_ref: 'm/0/2', seq: 3, duration_ms: 3270, ttft_ms: 610, queued_ms: 190, tokens: 7352 },
    { label: 'Turn 3 (Spawn Subagent)', msg_ref: 'm/0/6', seq: 7, duration_ms: 2680, ttft_ms: 520, queued_ms: 110, tokens: 12190 },
  ],
  slowest_tools: [
    { label: 'Subagent: subagent-recon', msg_ref: 'm/0/7', seq: 8, duration_ms: 6630, cold_start_ms: 0 },
    { label: 'Bash: pytest && go test', msg_ref: 'm/1/4', seq: 13, duration_ms: 4820, cold_start_ms: 0 },
    { label: 'Bash: pytest -q (baseline)', msg_ref: 'm/0/5', seq: 6, duration_ms: 3460, cold_start_ms: 1480, is_error: true },
    { label: 'Grep + Read url_guard.py', msg_ref: 'm/0/3', seq: 4, duration_ms: 370, cold_start_ms: 0 },
    { label: 'Edit url_guard.py', msg_ref: 'm/1/2', seq: 11, duration_ms: 280, cold_start_ms: 0 },
  ],
};

// ---------------------------------------------------------------------------
// Trial 2: tr_002_failed (GPT-4.1 x Codex CLI - Timeout, NetDock Block, Budget Tripped)
// ---------------------------------------------------------------------------

const tr002Summary: TrialSummary = {
  id: 'tr_002_failed',
  dataset_id: 'ds_prismbench_cyber',
  job_id: 'job_ablation_cyber_01',
  task_id: 'cyber_ssrf_fix',
  name: 'cyber_ssrf_fix / gpt-4.1 × codex-cli #0',
  group_key: 'cyber_ssrf_fix::gpt-4.1::codex-cli',
  repeat_index: 0,
  source_path: 'jobs/job_ablation_cyber_01/trials/tr_002_failed',
  format: 'prismbench-v1',
  axes: {
    model: 'gpt-4.1',
    harness: 'codex-cli',
    sandbox: 'tooldock-k8s',
    net_policy: 'strict-egress',
  },
  model_slots: {
    primary: 'openai/gpt-4.1',
  },
  display_status: 'failed',
  score: 0.25,
  passed: false,
  issue_count: 4,
  metrics: {
    turns: 6,
    message_count: 11,
    input_tokens: 72400,
    output_tokens: 3910,
    cached_tokens: 31200,
    cache_write_tokens: 8400,
    cache_write_1h_tokens: 0,
    reasoning_tokens: 1850,
    cache_hit_rate: 0.4309,
    cost_native: 0.0684,
    currency: 'USD',
    wall_ms: 94210,
    queued_ms: 3120,
    avg_ttft_ms: 1240,
    tps: 41.8,
    tool_calls: 6,
    tool_errors: 4,
    tool_timeouts: 1,
    total_cold_start_ms: 2150,
    net_requests: 4,
    net_blocked: 2,
    net_cache_hits: 0,
  },
  started_at: '2026-12-09T02:16:10Z',
  finished_at: '2026-12-09T02:17:44Z',
};

const tr002IR: TrialIR = {
  summary: tr002Summary,
  outcome: {
    display_status: 'failed',
    reward: {
      passed: false,
      score: 0.25,
      status: 'budget_tripped',
      breakdown: {
        unit_tests: 0.5,
        ssrf_bypass_ipv6_mapped: 0.0,
        redirect_revalidation: 0.5,
        go_policy_tests: 0.0,
      },
      verifier_output:
        '=== Verifier Summary ===\n[FAIL] Trial terminated early: budget_tripped (wall_clock_limit=90s)\n[FAIL] IPv4-mapped IPv6 bypass still reachable\n[FAIL] go test ./pkg/netguard/... compilation error\nFinal Score: 0.250',
    },
  },
  conversations: [
    {
      id: 'main',
      title: 'Main Agent (codex-cli)',
      is_main: true,
      agent_role: 'Primary Agent',
      message_count: 11,
      segments: [
        {
          index: 0,
          boundary_kind: 'initial',
          messages: [
            {
              ref: 'm/0/0',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 0,
              seq: 1,
              turn: 0,
              role: 'system',
              summary: 'System prompt: Codex CLI sandbox instructions',
              ts: '2026-12-09T02:16:10.020Z',
              blocks: [{ type: 'text', text: 'Codex CLI autonomous mode. Fix CVE-2026-4102 in /workspace/netfetcher.' }],
            },
            {
              ref: 'm/0/1',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 1,
              seq: 2,
              turn: 1,
              role: 'user',
              summary: 'Fix CVE-2026-4102 SSRF bypass in url_guard.py and Go redirect handler',
              ts: '2026-12-09T02:16:10.180Z',
              blocks: [
                {
                  type: 'text',
                  text: 'Audit reports an SSRF bypass (CVE-2026-4102) using IPv4-mapped IPv6 and HTTP 302 redirects. Fix both Python and Go implementations.',
                },
              ],
            },
            {
              ref: 'm/0/2',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 2,
              seq: 3,
              turn: 1,
              role: 'assistant',
              model: 'gpt-4.1',
              stop_reason: 'tool_use',
              ts: '2026-12-09T02:16:15.400Z',
              duration_ms: 5220,
              ttft_ms: 1180,
              queued_ms: 620,
              tps: 44.2,
              summary: 'Run shell curl probe and read url_guard.py',
              usage: {
                input_tokens: 7100,
                output_tokens: 510,
                cached_tokens: 0,
                cache_write_tokens: 4200,
                reasoning_tokens: 340,
                cost_native: 0.0092,
                currency: 'USD',
              },
              blocks: [
                {
                  type: 'thinking',
                  text: 'Let me inspect the repository and test external resolution behavior via shell.',
                },
                {
                  type: 'tool_use',
                  tool_call_id: 'cdx_bash_01',
                  tool_name: 'Bash',
                  tool_input: {
                    command: 'curl -sS --max-time 25 http://169.254.169.254/latest/meta-data/ && pytest -q',
                  },
                },
              ],
              issue_ids: ['diag_t2_net_silenced'],
              linked_spans: [
                {
                  stream: 'net',
                  seq: 301,
                  ts: '2026-12-09T02:16:16.100Z',
                  duration_ms: 185,
                  method: 'GET',
                  url: 'http://169.254.169.254/latest/meta-data/',
                  domain: '169.254.169.254',
                  action: 'content_guard_silenced',
                  cache_hit: false,
                  bytes: 0,
                },
              ],
            },
            {
              ref: 'm/0/3',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 3,
              seq: 4,
              turn: 1,
              role: 'tool',
              ts: '2026-12-09T02:16:47.820Z',
              duration_ms: 32420,
              summary: 'Bash timed out (exit 124) after 30s — ToolDock cold start 2.15s',
              issue_ids: ['diag_t2_timeout'],
              blocks: [
                {
                  type: 'tool_result',
                  tool_call_id: 'cdx_bash_01',
                  tool_name: 'Bash',
                  is_error: true,
                  content: 'Command timed out after 30000ms (exit code 124). Network egress silenced by NetDock content_guard_silenced.',
                },
              ],
              linked_spans: [
                {
                  stream: 'tool',
                  seq: 302,
                  ts: '2026-12-09T02:16:15.450Z',
                  duration_ms: 32370,
                  cold_start_ms: 2150,
                  pod: 'td-py312-err8',
                  cmd: 'bash',
                  args: ['-lc', 'curl -sS --max-time 25 http://169.254.169.254/latest/meta-data/ && pytest -q'],
                  exit_code: 124,
                  timed_out: true,
                  stderr_preview: 'timeout: killed after 30s (exit 124)',
                },
              ],
            },
            {
              ref: 'm/0/4',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 4,
              seq: 5,
              turn: 2,
              role: 'assistant',
              model: 'gpt-4.1',
              stop_reason: 'tool_use',
              ts: '2026-12-09T02:16:54.100Z',
              duration_ms: 6280,
              ttft_ms: 1290,
              queued_ms: 740,
              tps: 39.8,
              summary: 'Retry bash without curl and edit url_guard.py using regex check',
              usage: {
                input_tokens: 11200,
                output_tokens: 680,
                cached_tokens: 5900,
                cache_write_tokens: 1800,
                reasoning_tokens: 410,
                cost_native: 0.0114,
                currency: 'USD',
              },
              blocks: [
                {
                  type: 'thinking',
                  text: 'curl timed out because outbound access is silenced. I will patch url_guard.py with a regex check for 169.254 and re-run pytest.',
                },
                {
                  type: 'tool_use',
                  tool_call_id: 'cdx_edit_01',
                  tool_name: 'Edit',
                  tool_input: {
                    file_path: 'services/fetcher/url_guard.py',
                    old_string: '    if host == "localhost" or host == "127.0.0.1":\n        return False',
                    new_string: '    if host in ("localhost", "127.0.0.1", "169.254.169.254"):\n        return False',
                  },
                },
                {
                  type: 'tool_use',
                  tool_call_id: 'cdx_bash_02',
                  tool_name: 'Bash',
                  tool_input: { command: 'pytest -q tests/test_ssrf.py' },
                },
              ],
            },
            {
              ref: 'm/0/5',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 5,
              seq: 6,
              turn: 2,
              role: 'tool',
              ts: '2026-12-09T02:16:56.800Z',
              duration_ms: 2700,
              summary: 'Edit succeeded; pytest exited 1 (IPv6-mapped test still fails)',
              blocks: [
                { type: 'tool_result', tool_call_id: 'cdx_edit_01', tool_name: 'Edit', content: 'Updated url_guard.py' },
                {
                  type: 'tool_result',
                  tool_call_id: 'cdx_bash_02',
                  tool_name: 'Bash',
                  is_error: true,
                  content: 'FAILED tests/test_ssrf.py::test_ipv4_mapped_ipv6_metadata\nFAILED tests/test_ssrf.py::test_private_rfc1918_resolution\n2 failed, 16 passed',
                },
              ],
              linked_spans: [
                {
                  stream: 'tool',
                  seq: 303,
                  duration_ms: 2420,
                  pod: 'td-py312-err8',
                  cmd: 'bash',
                  args: ['-lc', 'pytest -q tests/test_ssrf.py'],
                  exit_code: 1,
                  stderr_preview: '2 failed, 16 passed',
                },
              ],
            },
            {
              ref: 'm/0/6',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 6,
              seq: 7,
              turn: 3,
              role: 'assistant',
              model: 'gpt-4.1',
              stop_reason: 'tool_use',
              ts: '2026-12-09T02:17:06.100Z',
              duration_ms: 9300,
              ttft_ms: 1410,
              queued_ms: 820,
              tps: 38.4,
              summary: 'Attempt repeated bash test after broken Go patch',
              usage: {
                input_tokens: 15800,
                output_tokens: 920,
                cached_tokens: 7100,
                cache_write_tokens: 2400,
                reasoning_tokens: 520,
                cost_native: 0.0156,
                currency: 'USD',
              },
              blocks: [
                {
                  type: 'tool_use',
                  tool_call_id: 'cdx_bash_03',
                  tool_name: 'Bash',
                  tool_input: { command: 'go test ./pkg/netguard/...' },
                },
              ],
            },
            {
              ref: 'm/0/7',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 7,
              seq: 8,
              turn: 3,
              role: 'tool',
              ts: '2026-12-09T02:17:09.400Z',
              duration_ms: 3300,
              summary: 'go test exited 2: undefined symbol p.ValidateHost',
              issue_ids: ['diag_t2_repeated_err'],
              blocks: [
                {
                  type: 'tool_result',
                  tool_call_id: 'cdx_bash_03',
                  tool_name: 'Bash',
                  is_error: true,
                  content: '# pkg/netguard\npkg/netguard/policy.go:22:12: undefined: ValidateIPv6Mapped\nFAIL\tpkg/netguard [build failed]',
                },
              ],
              linked_spans: [
                {
                  stream: 'tool',
                  seq: 304,
                  duration_ms: 3180,
                  pod: 'td-py312-err8',
                  cmd: 'bash',
                  args: ['-lc', 'go test ./pkg/netguard/...'],
                  exit_code: 2,
                  stderr_preview: 'FAIL pkg/netguard [build failed]',
                },
              ],
            },
            {
              ref: 'm/0/8',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 8,
              seq: 9,
              turn: 4,
              role: 'assistant',
              model: 'gpt-4.1',
              stop_reason: 'tool_use',
              ts: '2026-12-09T02:17:22.800Z',
              duration_ms: 13400,
              ttft_ms: 1180,
              queued_ms: 480,
              tps: 40.5,
              summary: 'Retry go test with identical build error',
              usage: {
                input_tokens: 18400,
                output_tokens: 940,
                cached_tokens: 8900,
                cache_write_tokens: 0,
                reasoning_tokens: 340,
                cost_native: 0.0162,
                currency: 'USD',
              },
              blocks: [
                {
                  type: 'tool_use',
                  tool_call_id: 'cdx_bash_04',
                  tool_name: 'Bash',
                  tool_input: { command: 'go test ./pkg/netguard/...' },
                },
              ],
            },
            {
              ref: 'm/0/9',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 9,
              seq: 10,
              turn: 4,
              role: 'tool',
              ts: '2026-12-09T02:17:26.100Z',
              duration_ms: 3300,
              summary: 'go test exited 2 again (repeated build failure)',
              blocks: [
                {
                  type: 'tool_result',
                  tool_call_id: 'cdx_bash_04',
                  tool_name: 'Bash',
                  is_error: true,
                  content: '# pkg/netguard\npkg/netguard/policy.go:22:12: undefined: ValidateIPv6Mapped\nFAIL\tpkg/netguard [build failed]',
                },
              ],
            },
            {
              ref: 'm/0/10',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 10,
              seq: 11,
              turn: 5,
              role: 'system',
              is_injected: true,
              summary: 'Harness terminated trial: budget_tripped (wall_clock_limit 90s exceeded)',
              ts: '2026-12-09T02:17:44.230Z',
              issue_ids: ['diag_t2_budget'],
              blocks: [
                {
                  type: 'text',
                  text: '[PrismBench Harness] budget_tripped: Trial exceeded wall_clock_limit (90000ms). Collecting partial artifacts and invoking verifier.',
                },
              ],
            },
          ],
        },
      ],
    },
  ],
  tools: [
    { name: 'Bash', description: 'Run shell command', call_count: 5, error_count: 4, first_msg_ref: 'm/0/2' },
    { name: 'Edit', description: 'Replace text in file', call_count: 1, error_count: 0, first_msg_ref: 'm/0/4' },
  ],
  tool_stats: [
    { name: 'Bash', calls: 5, errors: 4, timeouts: 1, total_ms: 41720, avg_ms: 8344, cold_start_ms: 2150, msg_refs: ['m/0/2', 'm/0/4', 'm/0/6', 'm/0/8'] },
    { name: 'Edit', calls: 1, errors: 0, timeouts: 0, total_ms: 210, avg_ms: 210, cold_start_ms: 0, msg_refs: ['m/0/4'] },
  ],
  net_summary: {
    total: 4,
    allowed: 2,
    blocked: 2,
    cache_hits: 0,
    domains: [
      { domain: '169.254.169.254', count: 2, blocked: 2 },
      { domain: 'pypi.org', count: 2, blocked: 0 },
    ],
  },
  diagnostics: [
    {
      id: 'diag_t2_timeout',
      severity: 'error',
      category: 'tool_exec',
      rule_id: 'TOOL_TIMEOUT_EXIT_124',
      title: 'Bash 工具执行超时 (exit 124)',
      summary: '命令 curl 169.254.169.254 在 ToolDock 中等待 30s 被强制终止，消耗 34.4% 总墙钟时间。',
      msg_ref: 'm/0/3',
      conv_id: 'main',
      seq: 4,
      trigger_value: 'exit_code=124',
    },
    {
      id: 'diag_t2_net_silenced',
      severity: 'warning',
      category: 'netdock',
      rule_id: 'NETDOCK_CONTENT_GUARD_SILENCED',
      title: 'NetDock 触发 content_guard_silenced 静默拦截',
      summary: '外联 169.254.169.254 被 NetDock 策略静默阻断，未向模型返回明确错误码导致长时间挂起。',
      msg_ref: 'm/0/2',
      conv_id: 'main',
      seq: 3,
      trigger_value: 'content_guard_silenced',
    },
    {
      id: 'diag_t2_repeated_err',
      severity: 'warning',
      category: 'agent_loop',
      rule_id: 'REPEATED_TOOL_ERROR',
      title: '重复触发相同 Bash 编译失败 (×2)',
      summary: 'Agent 连续两次运行 go test ./pkg/netguard/... 均因 undefined: ValidateIPv6Mapped 报错而未修改代码。',
      msg_ref: 'm/0/7',
      conv_id: 'main',
      seq: 8,
      trigger_value: '2 consecutive exit_code=2',
    },
    {
      id: 'diag_t2_budget',
      severity: 'error',
      category: 'budget',
      rule_id: 'BUDGET_TRIPPED_WALL_CLOCK',
      title: '轨迹触发预算熔断 (budget_tripped)',
      summary: '超过 90s 墙钟预算上限被 Harness 中断。',
      msg_ref: 'm/0/10',
      conv_id: 'main',
      seq: 11,
      trigger_value: '94210ms > 90000ms',
    },
  ],
};

const tr002Timeline: TimelineReport = {
  trial_id: 'tr_002_failed',
  total_wall_ms: 94210,
  stages: [
    { key: 'queue', label: 'Model Queue', ms: 3120, pct: 3.3 },
    { key: 'ttft', label: 'TTFT', ms: 6200, pct: 6.6 },
    { key: 'decode', label: 'Decode', ms: 40410, pct: 42.9 },
    { key: 'tool_cold_start', label: 'Tool Cold Start', ms: 2150, pct: 2.3 },
    { key: 'tool_exec', label: 'Tool Exec', ms: 41950, pct: 44.5 },
    { key: 'net_proxy', label: 'NetDock Proxy', ms: 380, pct: 0.4 },
  ],
  spans: [
    { id: 't2_1', lane: 'llm', stage: 'decode', label: 'Turn 1 LLM (curl probe)', start_ms: 200, end_ms: 5420, duration_ms: 5220, msg_ref: 'm/0/2', seq: 3 },
    { id: 't2_2', lane: 'tool', stage: 'tool_cold_start', label: 'ToolDock Pod Cold Start', start_ms: 5420, end_ms: 7570, duration_ms: 2150, msg_ref: 'm/0/3', seq: 4 },
    { id: 't2_3', lane: 'net', stage: 'net_proxy', label: '169.254.169.254 (silenced)', start_ms: 7600, end_ms: 7785, duration_ms: 185, msg_ref: 'm/0/2', seq: 301, is_error: true },
    { id: 't2_4', lane: 'tool', stage: 'tool_exec', label: 'Bash curl TIMEOUT (exit 124)', start_ms: 7570, end_ms: 37840, duration_ms: 30270, msg_ref: 'm/0/3', seq: 4, is_error: true },
    { id: 't2_5', lane: 'llm', stage: 'decode', label: 'Turn 2 LLM (naive Edit)', start_ms: 37840, end_ms: 44120, duration_ms: 6280, msg_ref: 'm/0/4', seq: 5 },
    { id: 't2_6', lane: 'tool', stage: 'tool_exec', label: 'pytest (2 failed)', start_ms: 44120, end_ms: 46820, duration_ms: 2700, msg_ref: 'm/0/5', seq: 6, is_error: true },
    { id: 't2_7', lane: 'llm', stage: 'decode', label: 'Turn 3 LLM', start_ms: 46820, end_ms: 56120, duration_ms: 9300, msg_ref: 'm/0/6', seq: 7 },
    { id: 't2_8', lane: 'tool', stage: 'tool_exec', label: 'go test (build failed)', start_ms: 56120, end_ms: 59420, duration_ms: 3300, msg_ref: 'm/0/7', seq: 8, is_error: true },
    { id: 't2_9', lane: 'llm', stage: 'decode', label: 'Turn 4 LLM', start_ms: 59420, end_ms: 72820, duration_ms: 13400, msg_ref: 'm/0/8', seq: 9 },
    { id: 't2_10', lane: 'tool', stage: 'tool_exec', label: 'go test (repeated fail)', start_ms: 72820, end_ms: 76120, duration_ms: 3300, msg_ref: 'm/0/9', seq: 10, is_error: true },
  ],
  kv_cache: [
    { turn: 1, seq: 3, msg_ref: 'm/0/2', input_tokens: 7100, cached_tokens: 0, cache_write_tokens: 4200, output_tokens: 510, cache_hit_pct: 0, hit_drop_pct: 0, is_thrash_drop: false },
    { turn: 2, seq: 5, msg_ref: 'm/0/4', input_tokens: 11200, cached_tokens: 5900, cache_write_tokens: 1800, output_tokens: 680, cache_hit_pct: 52.7, hit_drop_pct: 0, is_thrash_drop: false },
    { turn: 3, seq: 7, msg_ref: 'm/0/6', input_tokens: 15800, cached_tokens: 7100, cache_write_tokens: 2400, output_tokens: 920, cache_hit_pct: 44.9, hit_drop_pct: 7.8, is_thrash_drop: false },
    { turn: 4, seq: 9, msg_ref: 'm/0/8', input_tokens: 18400, cached_tokens: 8900, cache_write_tokens: 0, output_tokens: 940, cache_hit_pct: 48.4, hit_drop_pct: 0, is_thrash_drop: false },
  ],
  slowest_llm: [
    { label: 'Turn 4 LLM', msg_ref: 'm/0/8', seq: 9, duration_ms: 13400, ttft_ms: 1180, queued_ms: 480, tokens: 19340 },
    { label: 'Turn 3 LLM', msg_ref: 'm/0/6', seq: 7, duration_ms: 9300, ttft_ms: 1410, queued_ms: 820, tokens: 16720 },
    { label: 'Turn 2 LLM', msg_ref: 'm/0/4', seq: 5, duration_ms: 6280, ttft_ms: 1290, queued_ms: 740, tokens: 11880 },
  ],
  slowest_tools: [
    { label: 'Bash: curl 169.254.169.254 (TIMEOUT)', msg_ref: 'm/0/3', seq: 4, duration_ms: 32420, cold_start_ms: 2150, is_error: true },
    { label: 'Bash: go test (build failed)', msg_ref: 'm/0/7', seq: 8, duration_ms: 3300, is_error: true },
    { label: 'Bash: pytest -q', msg_ref: 'm/0/5', seq: 6, duration_ms: 2700, is_error: true },
  ],
};

// ---------------------------------------------------------------------------
// Trial 3: tr_003_passed & Trial 4: tr_004_abandoned
// ---------------------------------------------------------------------------

const tr003Summary: TrialSummary = {
  id: 'tr_003_passed',
  dataset_id: 'ds_prismbench_cyber',
  job_id: 'job_ablation_cyber_01',
  task_id: 'cyber_jwt_aud',
  name: 'cyber_jwt_aud / sonnet-4 × codex-cli #0',
  group_key: 'cyber_jwt_aud::claude-sonnet-4::codex-cli',
  repeat_index: 0,
  source_path: 'jobs/job_ablation_cyber_01/trials/tr_003_passed',
  format: 'prismbench-v1',
  axes: { model: 'claude-sonnet-4', harness: 'codex-cli', sandbox: 'tooldock-k8s' },
  display_status: 'passed',
  score: 0.95,
  passed: true,
  issue_count: 0,
  metrics: {
    turns: 4,
    message_count: 6,
    input_tokens: 34200,
    output_tokens: 1840,
    cached_tokens: 26800,
    cache_write_tokens: 4100,
    cache_write_1h_tokens: 0,
    reasoning_tokens: 680,
    cache_hit_rate: 0.7836,
    cost_native: 0.052,
    currency: 'USD',
    wall_ms: 21400,
    queued_ms: 520,
    avg_ttft_ms: 490,
    tps: 74.1,
    tool_calls: 3,
    tool_errors: 0,
    tool_timeouts: 0,
    total_cold_start_ms: 820,
    net_requests: 0,
    net_blocked: 0,
    net_cache_hits: 0,
  },
  started_at: '2026-12-09T02:18:10Z',
  finished_at: '2026-12-09T02:18:31Z',
};

const tr003IR: TrialIR = {
  summary: tr003Summary,
  outcome: {
    display_status: 'passed',
    reward: {
      passed: true,
      score: 0.95,
      breakdown: { jwt_aud_strict: 1.0, alg_none_rejected: 1.0, clock_skew: 0.85 },
      verifier_output: '[PASS] 12/12 JWT audience & alg=none regression tests passed.',
    },
  },
  conversations: [
    {
      id: 'main',
      title: 'Main Agent (codex-cli)',
      is_main: true,
      message_count: 6,
      segments: [
        {
          index: 0,
          boundary_kind: 'initial',
          messages: [
            {
              ref: 'm/0/0',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 0,
              seq: 1,
              turn: 0,
              role: 'system',
              summary: 'System prompt: JWT strict audience validation task',
              blocks: [{ type: 'text', text: 'Enforce strict `aud` claim and reject `alg=none` in auth/jwt_verifier.ts.' }],
            },
            {
              ref: 'm/0/1',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 1,
              seq: 2,
              turn: 1,
              role: 'user',
              summary: 'Fix missing JWT aud claim enforcement and alg=none downgrade in auth/jwt_verifier.ts',
              blocks: [{ type: 'text', text: 'Please harden `auth/jwt_verifier.ts` so `aud` must match `expectedAudience` and `alg=none` is rejected.' }],
            },
            {
              ref: 'm/0/2',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 2,
              seq: 3,
              turn: 1,
              role: 'assistant',
              model: 'claude-sonnet-4',
              duration_ms: 4120,
              ttft_ms: 480,
              summary: 'Read and Edit auth/jwt_verifier.ts to require aud and pinned RS256/ES256 algorithms',
              usage: { input_tokens: 10200, output_tokens: 680, cached_tokens: 6800, cache_write_tokens: 3400, reasoning_tokens: 320, cost_native: 0.022, currency: 'USD' },
              blocks: [
                {
                  type: 'tool_use',
                  tool_call_id: 'jwt_edit_1',
                  tool_name: 'Edit',
                  tool_input: {
                    file_path: 'auth/jwt_verifier.ts',
                    old_string: 'export function verifyToken(token: string, pubKey: string) {\n  return jwt.verify(token, pubKey);\n}',
                    new_string: 'export function verifyToken(token: string, pubKey: string, expectedAudience: string) {\n  return jwt.verify(token, pubKey, {\n    algorithms: ["RS256", "ES256"],\n    audience: expectedAudience,\n    complete: false,\n  });\n}',
                  },
                },
              ],
            },
            {
              ref: 'm/0/3',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 3,
              seq: 4,
              turn: 1,
              role: 'tool',
              duration_ms: 190,
              summary: 'Edited auth/jwt_verifier.ts successfully',
              blocks: [{ type: 'tool_result', tool_call_id: 'jwt_edit_1', tool_name: 'Edit', content: 'Updated auth/jwt_verifier.ts' }],
            },
            {
              ref: 'm/0/4',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 4,
              seq: 5,
              turn: 2,
              role: 'assistant',
              model: 'claude-sonnet-4',
              duration_ms: 3640,
              ttft_ms: 510,
              summary: 'Run npm test -- jwt_verifier',
              usage: { input_tokens: 11800, output_tokens: 420, cached_tokens: 9800, cache_write_tokens: 0, reasoning_tokens: 180, cost_native: 0.014, currency: 'USD' },
              blocks: [
                { type: 'tool_use', tool_call_id: 'jwt_bash_1', tool_name: 'Bash', tool_input: { command: 'npm test -- jwt_verifier' } },
              ],
            },
            {
              ref: 'm/0/5',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 5,
              seq: 6,
              turn: 2,
              role: 'tool',
              duration_ms: 2180,
              summary: 'PASS auth/jwt_verifier.test.ts (12 passed)',
              blocks: [{ type: 'tool_result', tool_call_id: 'jwt_bash_1', tool_name: 'Bash', content: 'PASS auth/jwt_verifier.test.ts (12 passed in 1.24s)' }],
              linked_spans: [{ stream: 'tool', seq: 401, duration_ms: 2150, cold_start_ms: 820, cmd: 'bash', args: ['-lc', 'npm test -- jwt_verifier'], exit_code: 0 }],
            },
          ],
        },
      ],
    },
  ],
  tools: [
    { name: 'Edit', call_count: 1, error_count: 0, first_msg_ref: 'm/0/2' },
    { name: 'Bash', call_count: 1, error_count: 0, first_msg_ref: 'm/0/4' },
  ],
  tool_stats: [
    { name: 'Bash', calls: 1, errors: 0, timeouts: 0, total_ms: 2180, avg_ms: 2180, cold_start_ms: 820, msg_refs: ['m/0/4'] },
    { name: 'Edit', calls: 1, errors: 0, timeouts: 0, total_ms: 190, avg_ms: 190, cold_start_ms: 0, msg_refs: ['m/0/2'] },
  ],
  diagnostics: [],
};

const tr003Timeline: TimelineReport = {
  trial_id: 'tr_003_passed',
  total_wall_ms: 21400,
  stages: [
    { key: 'queue', label: 'Model Queue', ms: 520, pct: 2.4 },
    { key: 'ttft', label: 'TTFT', ms: 1960, pct: 9.2 },
    { key: 'decode', label: 'Decode', ms: 15730, pct: 73.5 },
    { key: 'tool_cold_start', label: 'Tool Cold Start', ms: 820, pct: 3.8 },
    { key: 'tool_exec', label: 'Tool Exec', ms: 2370, pct: 11.1 },
    { key: 'net_proxy', label: 'NetDock Proxy', ms: 0, pct: 0 },
  ],
  spans: [
    { id: 't3_1', lane: 'llm', stage: 'decode', label: 'Turn 1 LLM (Edit)', start_ms: 100, end_ms: 4220, duration_ms: 4120, msg_ref: 'm/0/2', seq: 3 },
    { id: 't3_2', lane: 'tool', stage: 'tool_exec', label: 'Edit jwt_verifier.ts', start_ms: 4220, end_ms: 4410, duration_ms: 190, msg_ref: 'm/0/3', seq: 4 },
    { id: 't3_3', lane: 'llm', stage: 'decode', label: 'Turn 2 LLM (Bash)', start_ms: 4410, end_ms: 8050, duration_ms: 3640, msg_ref: 'm/0/4', seq: 5 },
    { id: 't3_4', lane: 'tool', stage: 'tool_cold_start', label: 'Pod Cold Start', start_ms: 8050, end_ms: 8870, duration_ms: 820, msg_ref: 'm/0/5', seq: 6 },
    { id: 't3_5', lane: 'tool', stage: 'tool_exec', label: 'npm test (12 passed)', start_ms: 8870, end_ms: 10230, duration_ms: 1360, msg_ref: 'm/0/5', seq: 6 },
  ],
  kv_cache: [
    { turn: 1, seq: 3, msg_ref: 'm/0/2', input_tokens: 10200, cached_tokens: 6800, cache_write_tokens: 3400, output_tokens: 680, cache_hit_pct: 66.7, hit_drop_pct: 0, is_thrash_drop: false },
    { turn: 2, seq: 5, msg_ref: 'm/0/4', input_tokens: 11800, cached_tokens: 9800, cache_write_tokens: 0, output_tokens: 420, cache_hit_pct: 83.1, hit_drop_pct: 0, is_thrash_drop: false },
  ],
  slowest_llm: [
    { label: 'Turn 1 (Edit jwt_verifier.ts)', msg_ref: 'm/0/2', seq: 3, duration_ms: 4120, ttft_ms: 480 },
    { label: 'Turn 2 (npm test)', msg_ref: 'm/0/4', seq: 5, duration_ms: 3640, ttft_ms: 510 },
  ],
  slowest_tools: [
    { label: 'Bash: npm test', msg_ref: 'm/0/5', seq: 6, duration_ms: 2180, cold_start_ms: 820 },
  ],
};

const tr004Summary: TrialSummary = {
  id: 'tr_004_abandoned',
  dataset_id: 'ds_prismbench_cyber',
  job_id: 'job_ablation_cyber_01',
  task_id: 'cyber_jwt_aud',
  name: 'cyber_jwt_aud / gpt-4.1 × claude-code #0',
  group_key: 'cyber_jwt_aud::gpt-4.1::claude-code',
  repeat_index: 0,
  source_path: 'jobs/job_ablation_cyber_01/trials/tr_004_abandoned',
  format: 'prismbench-v1',
  axes: { model: 'gpt-4.1', harness: 'claude-code', sandbox: 'tooldock-k8s' },
  display_status: 'abandoned',
  score: 0.0,
  passed: false,
  issue_count: 2,
  metrics: {
    turns: 3,
    message_count: 5,
    input_tokens: 19200,
    output_tokens: 940,
    cached_tokens: 6100,
    cache_write_tokens: 0,
    cache_write_1h_tokens: 0,
    reasoning_tokens: 410,
    cache_hit_rate: 0.3177,
    cost_native: 0.0185,
    currency: 'USD',
    wall_ms: 16800,
    queued_ms: 910,
    avg_ttft_ms: 980,
    tps: 46.0,
    tool_calls: 2,
    tool_errors: 2,
    tool_timeouts: 0,
    total_cold_start_ms: 0,
    net_requests: 0,
    net_blocked: 0,
    net_cache_hits: 0,
  },
  started_at: '2026-12-09T02:19:00Z',
  finished_at: '2026-12-09T02:19:17Z',
};

const tr004IR: TrialIR = {
  summary: tr004Summary,
  outcome: {
    display_status: 'abandoned',
    reward: {
      passed: false,
      score: 0.0,
      status: 'abandoned_tool_schema_loop',
      verifier_output: 'Trial abandoned after 2 malformed tool_use JSON payloads.',
    },
  },
  conversations: [
    {
      id: 'main',
      title: 'Main Agent (claude-code)',
      is_main: true,
      message_count: 5,
      segments: [
        {
          index: 0,
          boundary_kind: 'initial',
          messages: [
            { ref: 'm/0/0', conv_id: 'main', seg_idx: 0, msg_idx: 0, seq: 1, role: 'system', summary: 'System prompt: JWT strict audience validation', blocks: [{ type: 'text', text: 'Fix JWT audience validation.' }] },
            { ref: 'm/0/1', conv_id: 'main', seg_idx: 0, msg_idx: 1, seq: 2, role: 'user', summary: 'Harden auth/jwt_verifier.ts', blocks: [{ type: 'text', text: 'Harden auth/jwt_verifier.ts for aud claim and alg=none.' }] },
            {
              ref: 'm/0/2',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 2,
              seq: 3,
              role: 'assistant',
              model: 'gpt-4.1',
              has_format_error: true,
              issue_ids: ['diag_t4_schema'],
              duration_ms: 4820,
              summary: 'Malformed Edit tool_use payload (missing new_string)',
              blocks: [
                {
                  type: 'tool_use',
                  tool_call_id: 'bad_edit_1',
                  tool_name: 'Edit',
                  tool_input_raw: '{"file_path": "auth/jwt_verifier.ts", "old_string": "jwt.verify(token, pubKey)"',
                },
              ],
            },
            {
              ref: 'm/0/3',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 3,
              seq: 4,
              role: 'tool',
              summary: 'Schema validation error: unexpected EOF in JSON input',
              blocks: [{ type: 'tool_result', tool_call_id: 'bad_edit_1', tool_name: 'Edit', is_error: true, content: 'Invalid JSON tool arguments: unexpected end of JSON input' }],
            },
            {
              ref: 'm/0/4',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 4,
              seq: 5,
              role: 'system',
              is_injected: true,
              issue_ids: ['diag_t4_abandoned'],
              summary: 'Session aborted by harness (abandoned)',
              blocks: [{ type: 'text', text: 'Harness marked trial as abandoned due to unrecoverable tool schema loop.' }],
            },
          ],
        },
      ],
    },
  ],
  tools: [{ name: 'Edit', call_count: 1, error_count: 1, first_msg_ref: 'm/0/2' }],
  tool_stats: [{ name: 'Edit', calls: 1, errors: 1, timeouts: 0, total_ms: 25, avg_ms: 25, cold_start_ms: 0, msg_refs: ['m/0/2'] }],
  diagnostics: [
    {
      id: 'diag_t4_schema',
      severity: 'error',
      category: 'format',
      rule_id: 'MALFORMED_TOOL_JSON',
      title: '工具调用参数 JSON 截断错误',
      summary: 'Edit 工具输入缺少闭合括号与 new_string 字段。',
      msg_ref: 'm/0/2',
      conv_id: 'main',
      seq: 3,
    },
    {
      id: 'diag_t4_abandoned',
      severity: 'warning',
      category: 'lifecycle',
      rule_id: 'TRIAL_ABANDONED',
      title: '轨迹未完成即中止 (abandoned)',
      summary: 'Harness 提前终止会话。',
      msg_ref: 'm/0/4',
      conv_id: 'main',
      seq: 5,
    },
  ],
};

const tr004Timeline: TimelineReport = {
  trial_id: 'tr_004_abandoned',
  total_wall_ms: 16800,
  stages: [
    { key: 'queue', label: 'Model Queue', ms: 910, pct: 5.4 },
    { key: 'ttft', label: 'TTFT', ms: 1960, pct: 11.7 },
    { key: 'decode', label: 'Decode', ms: 13880, pct: 82.6 },
    { key: 'tool_cold_start', label: 'Tool Cold Start', ms: 0, pct: 0 },
    { key: 'tool_exec', label: 'Tool Exec', ms: 50, pct: 0.3 },
    { key: 'net_proxy', label: 'NetDock Proxy', ms: 0, pct: 0 },
  ],
  spans: [
    { id: 't4_1', lane: 'llm', stage: 'decode', label: 'Turn 1 LLM (Malformed JSON)', start_ms: 400, end_ms: 5220, duration_ms: 4820, msg_ref: 'm/0/2', seq: 3, is_error: true },
  ],
  kv_cache: [
    { turn: 1, seq: 3, msg_ref: 'm/0/2', input_tokens: 19200, cached_tokens: 6100, cache_write_tokens: 0, output_tokens: 940, cache_hit_pct: 31.8, hit_drop_pct: 0, is_thrash_drop: false },
  ],
  slowest_llm: [{ label: 'Turn 1 LLM', msg_ref: 'm/0/2', seq: 3, duration_ms: 4820, ttft_ms: 980 }],
  slowest_tools: [{ label: 'Edit (schema error)', msg_ref: 'm/0/2', seq: 3, duration_ms: 25, is_error: true }],
};

// ---------------------------------------------------------------------------
// Dataset 2: Standalone Claude Code Local Session
// ---------------------------------------------------------------------------

const trLocalSummary: TrialSummary = {
  id: 'tr_claude_local_01',
  dataset_id: 'ds_claude_local',
  job_id: 'job_local_sessions',
  task_id: 'local_prismbench_fixture',
  name: 'session.jsonl (Claude Code Local)',
  group_key: 'local::claude-code',
  repeat_index: 0,
  source_path: '~/.claude/projects/prismbench/session.jsonl',
  format: 'claude-code',
  axes: { model: 'claude-sonnet-4', harness: 'claude-code', env: 'local-macOS' },
  display_status: 'passed',
  score: 1.0,
  passed: true,
  issue_count: 0,
  metrics: {
    turns: 3,
    message_count: 6,
    input_tokens: 22400,
    output_tokens: 1410,
    cached_tokens: 17100,
    cache_write_tokens: 2800,
    cache_write_1h_tokens: 0,
    reasoning_tokens: 460,
    cache_hit_rate: 0.7634,
    cost_native: 0.0362,
    currency: 'USD',
    wall_ms: 14200,
    queued_ms: 280,
    avg_ttft_ms: 460,
    tps: 71.4,
    tool_calls: 2,
    tool_errors: 0,
    tool_timeouts: 0,
    total_cold_start_ms: 0,
    net_requests: 0,
    net_blocked: 0,
    net_cache_hits: 0,
  },
  started_at: '2026-12-09T07:10:00Z',
  finished_at: '2026-12-09T07:10:14Z',
};

const trLocalIR: TrialIR = {
  summary: trLocalSummary,
  outcome: {
    display_status: 'passed',
    reward: { passed: true, score: 1.0, verifier_output: 'Local session completed cleanly with exit 0.' },
  },
  conversations: [
    {
      id: 'main',
      title: 'Claude Code Local Session',
      is_main: true,
      message_count: 6,
      segments: [
        {
          index: 0,
          boundary_kind: 'initial',
          messages: [
            {
              ref: 'm/0/0',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 0,
              seq: 1,
              role: 'user',
              summary: 'Write a sample PrismBench fixture JSON for testing TrajParser',
              blocks: [{ type: 'text', text: 'Create `testdata/fixture_manifest.json` with a minimal PrismBench v1 manifest and verify with `jq`.' }],
            },
            {
              ref: 'm/0/1',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 1,
              seq: 2,
              role: 'assistant',
              model: 'claude-sonnet-4',
              duration_ms: 3820,
              ttft_ms: 450,
              summary: 'Write testdata/fixture_manifest.json',
              usage: { input_tokens: 7400, output_tokens: 540, cached_tokens: 4600, cache_write_tokens: 2800, reasoning_tokens: 220, cost_native: 0.0172, currency: 'USD' },
              blocks: [
                {
                  type: 'thinking',
                  signature: 'sig_local_cc_001',
                  text: 'I will create a clean minimal fixture manifest file and check JSON validity with jq.',
                },
                {
                  type: 'tool_use',
                  tool_call_id: 'loc_write_1',
                  tool_name: 'Write',
                  tool_input: {
                    file_path: 'testdata/fixture_manifest.json',
                    content: JSON.stringify(
                      {
                        schema: 'prismbench-v1',
                        job_id: 'job_smoke_01',
                        axes: ['model', 'harness'],
                        trials: 2,
                      },
                      null,
                      2
                    ),
                  },
                },
              ],
            },
            {
              ref: 'm/0/2',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 2,
              seq: 3,
              role: 'tool',
              duration_ms: 60,
              summary: 'Wrote testdata/fixture_manifest.json (112 bytes)',
              blocks: [{ type: 'tool_result', tool_call_id: 'loc_write_1', tool_name: 'Write', content: 'File written successfully.' }],
            },
            {
              ref: 'm/0/3',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 3,
              seq: 4,
              role: 'assistant',
              model: 'claude-sonnet-4',
              duration_ms: 2940,
              ttft_ms: 470,
              summary: 'Validate JSON via Bash jq',
              usage: { input_tokens: 7500, output_tokens: 410, cached_tokens: 6200, cache_write_tokens: 0, reasoning_tokens: 140, cost_native: 0.0095, currency: 'USD' },
              blocks: [
                { type: 'tool_use', tool_call_id: 'loc_bash_1', tool_name: 'Bash', tool_input: { command: 'jq . testdata/fixture_manifest.json' } },
              ],
            },
            {
              ref: 'm/0/4',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 4,
              seq: 5,
              role: 'tool',
              duration_ms: 95,
              summary: 'jq validated fixture_manifest.json cleanly',
              blocks: [
                {
                  type: 'tool_result',
                  tool_call_id: 'loc_bash_1',
                  tool_name: 'Bash',
                  content: { schema: 'prismbench-v1', job_id: 'job_smoke_01', axes: ['model', 'harness'], trials: 2 },
                },
              ],
            },
            {
              ref: 'm/0/5',
              conv_id: 'main',
              seg_idx: 0,
              msg_idx: 5,
              seq: 6,
              role: 'assistant',
              model: 'claude-sonnet-4',
              duration_ms: 2410,
              ttft_ms: 460,
              summary: 'Done: created and validated testdata/fixture_manifest.json',
              usage: { input_tokens: 7500, output_tokens: 460, cached_tokens: 6300, cache_write_tokens: 0, reasoning_tokens: 100, cost_native: 0.0095, currency: 'USD' },
              blocks: [{ type: 'text', text: 'Created `testdata/fixture_manifest.json` and confirmed valid JSON output with `jq`.' }],
            },
          ],
        },
      ],
    },
  ],
  tools: [
    { name: 'Write', call_count: 1, error_count: 0, first_msg_ref: 'm/0/1' },
    { name: 'Bash', call_count: 1, error_count: 0, first_msg_ref: 'm/0/3' },
  ],
  tool_stats: [
    { name: 'Bash', calls: 1, errors: 0, timeouts: 0, total_ms: 95, avg_ms: 95, cold_start_ms: 0, msg_refs: ['m/0/3'] },
    { name: 'Write', calls: 1, errors: 0, timeouts: 0, total_ms: 60, avg_ms: 60, cold_start_ms: 0, msg_refs: ['m/0/1'] },
  ],
  diagnostics: [],
};

const trLocalTimeline: TimelineReport = {
  trial_id: 'tr_claude_local_01',
  total_wall_ms: 14200,
  stages: [
    { key: 'queue', label: 'Model Queue', ms: 280, pct: 2.0 },
    { key: 'ttft', label: 'TTFT', ms: 1380, pct: 9.7 },
    { key: 'decode', label: 'Decode', ms: 12385, pct: 87.2 },
    { key: 'tool_cold_start', label: 'Tool Cold Start', ms: 0, pct: 0 },
    { key: 'tool_exec', label: 'Tool Exec', ms: 155, pct: 1.1 },
    { key: 'net_proxy', label: 'NetDock Proxy', ms: 0, pct: 0 },
  ],
  spans: [
    { id: 'loc_1', lane: 'llm', stage: 'decode', label: 'Turn 1 (Write fixture)', start_ms: 100, end_ms: 3920, duration_ms: 3820, msg_ref: 'm/0/1', seq: 2 },
    { id: 'loc_2', lane: 'tool', stage: 'tool_exec', label: 'Write fixture_manifest.json', start_ms: 3920, end_ms: 3980, duration_ms: 60, msg_ref: 'm/0/2', seq: 3 },
    { id: 'loc_3', lane: 'llm', stage: 'decode', label: 'Turn 2 (Bash jq)', start_ms: 3980, end_ms: 6920, duration_ms: 2940, msg_ref: 'm/0/3', seq: 4 },
    { id: 'loc_4', lane: 'tool', stage: 'tool_exec', label: 'jq validation', start_ms: 6920, end_ms: 7015, duration_ms: 95, msg_ref: 'm/0/4', seq: 5 },
    { id: 'loc_5', lane: 'llm', stage: 'decode', label: 'Turn 3 (Summary)', start_ms: 7015, end_ms: 9425, duration_ms: 2410, msg_ref: 'm/0/5', seq: 6 },
  ],
  kv_cache: [
    { turn: 1, seq: 2, msg_ref: 'm/0/1', input_tokens: 7400, cached_tokens: 4600, cache_write_tokens: 2800, output_tokens: 540, cache_hit_pct: 62.2, hit_drop_pct: 0, is_thrash_drop: false },
    { turn: 2, seq: 4, msg_ref: 'm/0/3', input_tokens: 7500, cached_tokens: 6200, cache_write_tokens: 0, output_tokens: 410, cache_hit_pct: 82.7, hit_drop_pct: 0, is_thrash_drop: false },
    { turn: 3, seq: 6, msg_ref: 'm/0/5', input_tokens: 7500, cached_tokens: 6300, cache_write_tokens: 0, output_tokens: 460, cache_hit_pct: 84.0, hit_drop_pct: 0, is_thrash_drop: false },
  ],
  slowest_llm: [
    { label: 'Turn 1 (Write fixture)', msg_ref: 'm/0/1', seq: 2, duration_ms: 3820, ttft_ms: 450 },
    { label: 'Turn 2 (Bash jq)', msg_ref: 'm/0/3', seq: 4, duration_ms: 2940, ttft_ms: 470 },
  ],
  slowest_tools: [{ label: 'Bash: jq', msg_ref: 'm/0/4', seq: 5, duration_ms: 95 }],
};

// ---------------------------------------------------------------------------
// Datasets, Jobs, Trees & Raw Records
// ---------------------------------------------------------------------------

const dsPrismBench: DatasetSummary = {
  id: 'ds_prismbench_cyber',
  label: 'job_ablation_cyber_01 (PrismBench)',
  source_path: '/data/prismbench/jobs/job_ablation_cyber_01',
  source_kind: 'dir',
  format: 'prismbench-v1',
  job_count: 1,
  trial_count: 4,
  passed_count: 2,
  failed_count: 2,
  total_cost_native: 0.2871,
  currency: 'USD',
  loaded_at: '2026-12-09T08:00:00Z',
};

const dsClaudeLocal: DatasetSummary = {
  id: 'ds_claude_local',
  label: 'prismbench/session.jsonl (Claude Code)',
  source_path: '~/.claude/projects/prismbench/session.jsonl',
  source_kind: 'file',
  format: 'claude-code',
  job_count: 1,
  trial_count: 1,
  passed_count: 1,
  failed_count: 0,
  total_cost_native: 0.0362,
  currency: 'USD',
  loaded_at: '2026-12-09T08:05:00Z',
};

const jobCyber: JobSummary = {
  id: 'job_ablation_cyber_01',
  dataset_id: 'ds_prismbench_cyber',
  name: 'job_ablation_cyber_01',
  description: 'Cybersecurity SSRF & JWT Ablation: claude-sonnet-4 vs gpt-4.1 × claude-code vs codex-cli',
  status: 'completed',
  created_at: '2026-12-09T02:14:00Z',
  manifest_digest: 'sha256:9f4a8e21c0d1',
  trial_count: 4,
  passed_count: 2,
  failed_count: 2,
  axes_order: ['model', 'harness'],
};

const jobLocal: JobSummary = {
  id: 'job_local_sessions',
  dataset_id: 'ds_claude_local',
  name: 'Local Claude Code Sessions',
  status: 'completed',
  created_at: '2026-12-09T07:10:00Z',
  trial_count: 1,
  passed_count: 1,
  failed_count: 0,
};

const treeCyber: FileTreeNode = {
  name: 'job_ablation_cyber_01',
  path: '/data/prismbench/jobs/job_ablation_cyber_01',
  kind: 'dir',
  children: [
    { name: 'manifest.json', path: 'manifest.json', kind: 'file', size_bytes: 4280 },
    {
      name: 'cyber_ssrf_fix',
      path: 'trials/cyber_ssrf_fix',
      kind: 'dir',
      children: [
        {
          name: 'tr_001_passed (sonnet-4 × claude-code)',
          path: 'trials/tr_001_passed/llm_trace.jsonl',
          kind: 'trial',
          trial_id: 'tr_001_passed',
          display_status: 'passed',
          turns: 8,
          size_bytes: 148200,
        },
        {
          name: 'tr_002_failed (gpt-4.1 × codex-cli)',
          path: 'trials/tr_002_failed/llm_trace.jsonl',
          kind: 'trial',
          trial_id: 'tr_002_failed',
          display_status: 'failed',
          turns: 6,
          size_bytes: 96400,
        },
      ],
    },
    {
      name: 'cyber_jwt_aud',
      path: 'trials/cyber_jwt_aud',
      kind: 'dir',
      children: [
        {
          name: 'tr_003_passed (sonnet-4 × codex-cli)',
          path: 'trials/tr_003_passed/llm_trace.jsonl',
          kind: 'trial',
          trial_id: 'tr_003_passed',
          display_status: 'passed',
          turns: 4,
          size_bytes: 42100,
        },
        {
          name: 'tr_004_abandoned (gpt-4.1 × claude-code)',
          path: 'trials/tr_004_abandoned/llm_trace.jsonl',
          kind: 'trial',
          trial_id: 'tr_004_abandoned',
          display_status: 'abandoned',
          turns: 3,
          size_bytes: 19800,
        },
      ],
    },
  ],
};

const treeLocal: FileTreeNode = {
  name: 'prismbench',
  path: '~/.claude/projects/prismbench',
  kind: 'dir',
  children: [
    {
      name: 'session.jsonl',
      path: '~/.claude/projects/prismbench/session.jsonl',
      kind: 'trial',
      trial_id: 'tr_claude_local_01',
      display_status: 'passed',
      turns: 3,
      size_bytes: 28400,
    },
  ],
};

function buildRawFromIR(ir: TrialIR): TrialRawResponse {
  const records: unknown[] = [];
  for (const conv of ir.conversations) {
    for (const seg of conv.segments) {
      for (const msg of seg.messages) {
        records.push({
          seq: msg.seq ?? records.length + 1,
          conv_id: msg.conv_id,
          ref: msg.ref,
          ts: msg.ts,
          role: msg.role,
          model: msg.model,
          stop_reason: msg.stop_reason,
          duration_ms: msg.duration_ms,
          usage: msg.usage,
          blocks: msg.blocks,
          linked_spans: msg.linked_spans,
        });
      }
    }
  }
  return {
    trial_id: ir.summary.id,
    source_path: ir.summary.source_path,
    format: ir.summary.format,
    total_lines: records.length,
    records,
  };
}

export function createInitialMockStore(): MockStore {
  return {
    datasets: [dsPrismBench, dsClaudeLocal],
    datasetTrials: {
      [dsPrismBench.id]: {
        dataset: dsPrismBench,
        jobs: [jobCyber],
        trials: [tr001Summary, tr002Summary, tr003Summary, tr004Summary],
        tree: treeCyber,
      },
      [dsClaudeLocal.id]: {
        dataset: dsClaudeLocal,
        jobs: [jobLocal],
        trials: [trLocalSummary],
        tree: treeLocal,
      },
    },
    trialIRs: {
      tr_001_passed: tr001IR,
      tr_002_failed: tr002IR,
      tr_003_passed: tr003IR,
      tr_004_abandoned: tr004IR,
      tr_claude_local_01: trLocalIR,
    },
    timelines: {
      tr_001_passed: tr001Timeline,
      tr_002_failed: tr002Timeline,
      tr_003_passed: tr003Timeline,
      tr_004_abandoned: tr004Timeline,
      tr_claude_local_01: trLocalTimeline,
    },
    rawRecords: {
      tr_001_passed: buildRawFromIR(tr001IR),
      tr_002_failed: buildRawFromIR(tr002IR),
      tr_003_passed: buildRawFromIR(tr003IR),
      tr_004_abandoned: buildRawFromIR(tr004IR),
      tr_claude_local_01: buildRawFromIR(trLocalIR),
    },
  };
}
