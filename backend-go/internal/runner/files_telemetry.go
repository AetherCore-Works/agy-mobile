package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// --- LocalRunner Inbox/Outbox & Telemetry ---

func (r *LocalRunner) SaveToInbox(_ context.Context, localTmpPath, cleanName string) (string, error) {
	if err := os.MkdirAll(r.cfg.Dirs.InboxDir, 0o755); err != nil {
		return "", err
	}
	dest := filepath.Join(r.cfg.Dirs.InboxDir, cleanName)
	src, err := os.Open(localTmpPath)
	if err != nil {
		return "", err
	}
	defer src.Close()

	dst, err := os.Create(dest)
	if err != nil {
		return "", err
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		return "", err
	}
	return dest, nil
}

func (r *LocalRunner) ListOutbox(_ context.Context) ([]OutboxFile, error) {
	if err := os.MkdirAll(r.cfg.Dirs.OutboxDir, 0o755); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(r.cfg.Dirs.OutboxDir)
	if err != nil {
		return nil, err
	}
	out := []OutboxFile{}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		info, err := ent.Info()
		if err != nil {
			continue
		}
		out = append(out, OutboxFile{
			Name:  ent.Name(),
			Size:  info.Size(),
			Mtime: float64(info.ModTime().UnixNano()) / 1e9,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mtime > out[j].Mtime })
	return out, nil
}

func openLocalDirFile(dir, filename string) (io.ReadCloser, func() error, error) {
	p := filepath.Join(dir, filename)
	f, err := os.Open(p)
	if err != nil {
		return nil, nil, err
	}
	return f, f.Close, nil
}

func (r *LocalRunner) OpenInboxFile(_ context.Context, filename string) (io.ReadCloser, func() error, error) {
	return openLocalDirFile(r.cfg.Dirs.InboxDir, filename)
}

func (r *LocalRunner) OpenOutboxFile(_ context.Context, filename string) (io.ReadCloser, func() error, error) {
	return openLocalDirFile(r.cfg.Dirs.OutboxDir, filename)
}

func (r *LocalRunner) DeleteOutboxFile(_ context.Context, filename string) error {
	p := filepath.Join(r.cfg.Dirs.OutboxDir, filename)
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (r *LocalRunner) GetTelemetry(ctx context.Context) TelemetryData {
	var data TelemetryData

	// 1. NVIDIA GPU (if nvidia-smi is available)
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(
		cctx,
		"nvidia-smi",
		"--query-gpu=name,memory.used,memory.total,temperature.gpu",
		"--format=csv,noheader,nounits",
	).Output(); err == nil {
		parts := strings.Split(strings.TrimSpace(string(out)), ", ")
		if len(parts) >= 4 {
			used, _ := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			tot, _ := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
			temp, _ := strconv.ParseFloat(strings.TrimSpace(parts[3]), 64)
			data.GPU = &GPUInfo{
				Name:        strings.TrimSpace(parts[0]),
				VRAMUsedMB:  int(math.Round(used)),
				VRAMTotalMB: int(math.Round(tot)),
				TempC:       int(math.Round(temp)),
			}
		}
	}

	// 2. RAM from /proc/meminfo (Linux)
	if f, err := os.Open("/proc/meminfo"); err == nil {
		var totalKB, availKB int
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			k, v, ok := strings.Cut(scanner.Text(), ":")
			if !ok {
				continue
			}
			fields := strings.Fields(v)
			if len(fields) == 0 {
				continue
			}
			n, _ := strconv.Atoi(fields[0])
			switch k {
			case "MemTotal":
				totalKB = n
			case "MemAvailable":
				availKB = n
			}
		}
		_ = f.Close()
		if totalKB > 0 {
			totMB := totalKB / 1024
			availMB := availKB / 1024
			data.RAM = &RAMInfo{UsedMB: totMB - availMB, TotalMB: totMB}
		}
	}

	// 3. CPU thermal sensors (Linux hwmon)
	if paths, err := filepath.Glob("/sys/class/hwmon/hwmon*/temp1_input"); err == nil {
		maxC := -1.0
		for i, p := range paths {
			if i >= 4 {
				break
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			milli, err := strconv.Atoi(strings.TrimSpace(string(raw)))
			if err != nil {
				continue
			}
			c := float64(milli) / 1000.0
			if c > maxC {
				maxC = c
			}
		}
		if maxC >= 0 {
			rounded := math.Round(maxC*10) / 10
			data.CPUTemp = &rounded
		}
	}

	return data
}

// --- SSHRunner Inbox/Outbox & Telemetry ---

func (r *SSHRunner) SaveToInbox(ctx context.Context, localTmpPath, cleanName string) (string, error) {
	t := r.resolveTarget(ctx)
	remotePath := fmt.Sprintf("%s/%s", strings.TrimRight(t.inboxDir, "/\\"), cleanName)
	scpArgs := []string{
		"-i", r.cfg.SSHKey,
		"-P", t.port,
		"-o", "UserKnownHostsFile=/dev/null",
		"-o", "StrictHostKeyChecking=no",
		"-o", "BatchMode=yes",
		localTmpPath,
		fmt.Sprintf("%s@%s:%s", t.user, t.host, remotePath),
	}
	cmd := exec.CommandContext(ctx, "scp", scpArgs...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("SCP falhou: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	return remotePath, nil
}

func (r *SSHRunner) ListOutbox(ctx context.Context) ([]OutboxFile, error) {
	t := r.resolveTarget(ctx)
	var cmdStr string
	if t.osName == "windows" {
		cmdStr = fmt.Sprintf(
			`powershell -NoProfile -Command "$p=%s; New-Item -ItemType Directory -Force -Path $p | Out-Null; $items = @(Get-ChildItem -LiteralPath $p -File | ForEach-Object { @{ name=$_.Name; size=[int64]$_.Length; mtime=[double]([DateTimeOffset]$_.LastWriteTimeUtc).ToUnixTimeSeconds() } }); ConvertTo-Json -InputObject $items -Compress"`,
			winPowerShellQuote(t.outboxDir),
		)
	} else {
		cmdStr = fmt.Sprintf(
			`python3 -c 'import os,sys,json; p=sys.argv[1]; os.makedirs(p,exist_ok=True); print(json.dumps([{"name":f,"size":os.path.getsize(os.path.join(p,f)),"mtime":os.path.getmtime(os.path.join(p,f))} for f in sorted(os.listdir(p)) if os.path.isfile(os.path.join(p,f))]))' %s`,
			shellQuote(t.outboxDir),
		)
	}
	stdout, err := r.runSSH(ctx, cmdStr, 4*time.Second)
	if err != nil || stdout == "" {
		return []OutboxFile{}, nil
	}
	var files []OutboxFile
	if json.Unmarshal([]byte(stdout), &files) != nil {
		return []OutboxFile{}, nil
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Mtime > files[j].Mtime })
	return files, nil
}

func (r *SSHRunner) openSSHDirFile(ctx context.Context, t sshTarget, dir, filename string) (io.ReadCloser, func() error, error) {
	remotePath := fmt.Sprintf("%s/%s", strings.TrimRight(dir, "/\\"), filename)
	var cmdStr string
	if t.osName == "windows" {
		cmdStr = "cmd /c type " + `"` + strings.ReplaceAll(remotePath, "/", `\`) + `"`
	} else {
		cmdStr = "cat " + shellQuote(remotePath)
	}
	args := append(r.sshBaseArgsFor(t, 5), cmdStr)
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	return stdout, cmd.Wait, nil
}

func (r *SSHRunner) OpenInboxFile(ctx context.Context, filename string) (io.ReadCloser, func() error, error) {
	t := r.resolveTarget(ctx)
	return r.openSSHDirFile(ctx, t, t.inboxDir, filename)
}

func (r *SSHRunner) OpenOutboxFile(ctx context.Context, filename string) (io.ReadCloser, func() error, error) {
	t := r.resolveTarget(ctx)
	return r.openSSHDirFile(ctx, t, t.outboxDir, filename)
}

func (r *SSHRunner) DeleteOutboxFile(ctx context.Context, filename string) error {
	t := r.resolveTarget(ctx)
	remotePath := fmt.Sprintf("%s/%s", strings.TrimRight(t.outboxDir, "/\\"), filename)
	if t.osName == "windows" {
		_, err := r.runSSH(ctx, "powershell -NoProfile -Command \"Remove-Item -LiteralPath "+winPowerShellQuote(remotePath)+" -Force -ErrorAction SilentlyContinue\"", 4*time.Second)
		return err
	}
	_, err := r.runSSH(ctx, "rm -f "+shellQuote(remotePath), 4*time.Second)
	return err
}

func (r *SSHRunner) GetTelemetry(ctx context.Context) TelemetryData {
	const pyCmd = `python3 -c 'import json,subprocess,glob
res={"gpu":None,"cpu_temp":None,"ram":None}
try:
 o=subprocess.check_output(["nvidia-smi","--query-gpu=name,memory.used,memory.total,temperature.gpu","--format=csv,noheader,nounits"],timeout=2).decode().strip().split(", ")
 res["gpu"]={"name":o[0],"vram_used_mb":round(float(o[1])),"vram_total_mb":round(float(o[2])),"temp_c":round(float(o[3]))}
except Exception: pass
try:
 m={k:int(v.split()[0]) for k,v in (l.split(":") for l in open("/proc/meminfo") if ":" in l)}
 tot=m.get("MemTotal",0)//1024; avail=m.get("MemAvailable",0)//1024
 res["ram"]={"used_mb":tot-avail,"total_mb":tot}
except Exception: pass
try:
 temps=[int(open(p).read().strip())/1000 for p in glob.glob("/sys/class/hwmon/hwmon*/temp1_input")[:4]]
 if temps: res["cpu_temp"]=round(max(temps),1)
except Exception: pass
print(json.dumps(res))'`

	stdout, err := r.runSSH(ctx, pyCmd, 4*time.Second)
	if err != nil || stdout == "" {
		return TelemetryData{}
	}
	var data TelemetryData
	_ = json.Unmarshal([]byte(stdout), &data)
	return data
}

// --- Native AGY Swarm State Reader ---

const (
	swarmMaxMetaBytes  = 256 * 1024
	swarmMaxBoardBytes = 2 * 1024 * 1024
)

var swarmMentionRe = regexp.MustCompile(`@([a-zA-Z0-9][a-zA-Z0-9_-]*)`)

func extractSwarmMentions(text string) []string {
	matches := swarmMentionRe.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		name := strings.ToLower(m[1])
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, m[1])
	}
	return out
}

func readBoundedFile(path string, maxBytes int64, tail bool) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	if !tail || info.Size() <= maxBytes {
		b, err := io.ReadAll(io.LimitReader(f, maxBytes))
		if err != nil {
			return nil
		}
		return b
	}
	offset := info.Size() - maxBytes
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(f, maxBytes))
	if err != nil {
		return nil
	}
	if idx := bytes.IndexByte(b, '\n'); idx >= 0 && idx+1 < len(b) {
		return b[idx+1:]
	}
	return b
}

func parseSwarmState(convID string, swarmRaw, membersRaw, planRaw, boardRaw []byte, afterSeq int) *SwarmState {
	state := &SwarmState{
		HasSwarm:       true,
		ConversationID: convID,
		Members:        []SwarmMember{},
		Posts:          []SwarmBoardPost{},
	}

	if len(swarmRaw) > 0 {
		var meta struct {
			Backend   string `json:"backend"`
			SwarmID   string `json:"swarm_id"`
			CreatedAt string `json:"created_at"`
		}
		if json.Unmarshal(swarmRaw, &meta) == nil {
			state.Backend = meta.Backend
			state.SwarmID = meta.SwarmID
			state.CreatedAt = meta.CreatedAt
		}
	}

	if len(membersRaw) > 0 {
		var mf struct {
			Title   string `json:"title"`
			Members map[string]struct {
				ConversationID string `json:"conversation_id"`
				Role           string `json:"role"`
				DesiredState   string `json:"desired_state"`
				AppliedModel   string `json:"applied_model"`
				DesiredModel   string `json:"desired_model"`
				Model          string `json:"model"`
				WorkspaceMode  string `json:"workspace_mode"`
				Phase          string `json:"phase"`
				LastReadSeq    int    `json:"last_read_seq"`
				Killed         bool   `json:"killed"`
			} `json:"members"`
		}
		if json.Unmarshal(membersRaw, &mf) == nil {
			state.Title = strings.TrimSpace(mf.Title)
			for name, entry := range mf.Members {
				model := strings.TrimSpace(entry.Model)
				if model == "" {
					model = strings.TrimSpace(entry.AppliedModel)
				}
				if model == "" {
					model = strings.TrimSpace(entry.DesiredModel)
				}
				m := SwarmMember{
					Name:           name,
					ConversationID: entry.ConversationID,
					Role:           entry.Role,
					Phase:          entry.Phase,
					DesiredState:   entry.DesiredState,
					Model:          model,
					WorkspaceMode:  entry.WorkspaceMode,
					LastReadSeq:    entry.LastReadSeq,
					Killed:         entry.Killed,
				}
				if !m.Killed {
					phase := strings.ToUpper(strings.TrimSpace(m.Phase))
					desired := strings.ToUpper(strings.TrimSpace(m.DesiredState))
					if phase == "RUNNING" || phase == "WORKING" || desired == "RUNNING" || desired == "WORKING" {
						state.ActiveCount++
					}
				}
				state.Members = append(state.Members, m)
			}
			sort.Slice(state.Members, func(i, j int) bool {
				a, b := state.Members[i], state.Members[j]
				rank := func(m SwarmMember) int {
					if m.Role == "coordinator" || m.Name == "coordinator" {
						return 0
					}
					if m.Killed {
						return 2
					}
					return 1
				}
				ra, rb := rank(a), rank(b)
				if ra != rb {
					return ra < rb
				}
				return strings.ToLower(a.Name) < strings.ToLower(b.Name)
			})
		}
	}

	if len(planRaw) > 0 {
		var plan SwarmPlan
		if json.Unmarshal(planRaw, &plan) == nil {
			if plan.Tasks == nil {
				plan.Tasks = map[string]string{}
			}
			if plan.Threads == nil {
				plan.Threads = []SwarmThread{}
			}
			state.Plan = &plan
		}
	}

	if len(boardRaw) > 0 {
		scanner := bufio.NewScanner(bytes.NewReader(boardRaw))
		scanner.Buffer(make([]byte, 32*1024), 512*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var raw struct {
				Seq       int    `json:"seq"`
				Agent     string `json:"agent"`
				Text      string `json:"text"`
				Time      string `json:"time"`
				Kind      string `json:"kind"`
				RequestID string `json:"request_id"`
			}
			if json.Unmarshal([]byte(line), &raw) != nil || raw.Seq <= 0 {
				continue
			}
			state.TotalPosts++
			if raw.Seq > state.LatestSeq {
				state.LatestSeq = raw.Seq
			}
			if raw.Seq <= afterSeq {
				continue
			}
			state.Posts = append(state.Posts, SwarmBoardPost{
				Seq:       raw.Seq,
				Agent:     raw.Agent,
				Text:      raw.Text,
				Time:      raw.Time,
				Kind:      raw.Kind,
				RequestID: raw.RequestID,
				Mentions:  extractSwarmMentions(raw.Text),
				IsDone:    strings.Contains(strings.ToLower(raw.Text), "[done]"),
			})
		}
	}

	return state
}

func (r *LocalRunner) GetSwarmState(_ context.Context, convID string, afterSeq int) (*SwarmState, error) {
	cleanID, err := validateConversationID(convID)
	if err != nil {
		return nil, err
	}
	swarmDir := filepath.Join(filepath.Clean(r.brainDir()), cleanID, ".system_generated", "swarm")
	info, err := os.Stat(swarmDir)
	if err != nil || !info.IsDir() {
		return &SwarmState{
			HasSwarm:       false,
			ConversationID: cleanID,
			Members:        []SwarmMember{},
			Posts:          []SwarmBoardPost{},
		}, nil
	}
	swarmRaw := readBoundedFile(filepath.Join(swarmDir, "swarm.json"), swarmMaxMetaBytes, false)
	membersRaw := readBoundedFile(filepath.Join(swarmDir, "members.json"), swarmMaxMetaBytes, false)
	planRaw := readBoundedFile(filepath.Join(swarmDir, "plan.json"), swarmMaxMetaBytes, false)
	boardRaw := readBoundedFile(filepath.Join(swarmDir, "board.jsonl"), swarmMaxBoardBytes, true)
	return parseSwarmState(cleanID, swarmRaw, membersRaw, planRaw, boardRaw, afterSeq), nil
}

func (r *SSHRunner) GetSwarmState(ctx context.Context, convID string, afterSeq int) (*SwarmState, error) {
	cleanID, err := validateConversationID(convID)
	if err != nil {
		return nil, err
	}
	t := r.resolveTarget(ctx)
	var cmdStr string
	if t.osName == "windows" {
		cmdStr = fmt.Sprintf(
			`powershell -NoProfile -Command "$bid=%s; $b=if($env:AGY_BRAIN_DIR){$env:AGY_BRAIN_DIR}else{Join-Path $env:USERPROFILE '.gemini\antigravity-cli\brain'}; $d=Join-Path (Join-Path (Join-Path $b $bid) '.system_generated') 'swarm'; if(-not (Test-Path -LiteralPath $d -PathType Container)){'{\"exists\":false}';exit}; function rf($n,$m,$tl){$p=Join-Path $d $n; if(-not (Test-Path -LiteralPath $p -PathType Leaf)){return ''}; $fi=Get-Item -LiteralPath $p; if($tl -and $fi.Length -gt $m){$fs=[IO.File]::OpenRead($p); try{$fs.Seek(-$m,[IO.SeekOrigin]::End)|Out-Null; $buf=New-Object byte[] $m; [void]$fs.Read($buf,0,$m); $s=[Text.Encoding]::UTF8.GetString($buf); $i=$s.IndexOf([char]10); if($i -ge 0 -and $i+1 -lt $s.Length){return $s.Substring($i+1)}; return $s} finally{$fs.Close()}}; $c=[IO.File]::ReadAllBytes($p); if($c.Length -gt $m){$c=$c[0..($m-1)]}; return [Text.Encoding]::UTF8.GetString($c)}; $o=@{exists=$true;swarm=(rf 'swarm.json' 262144 $false);members=(rf 'members.json' 262144 $false);plan=(rf 'plan.json' 262144 $false);board=(rf 'board.jsonl' 2097152 $true)}; ConvertTo-Json -InputObject $o -Compress"`,
			winPowerShellQuote(cleanID),
		)
	} else {
		cmdStr = fmt.Sprintf(
			`python3 -c 'import os,sys,json; bid=sys.argv[1]; b=os.path.normpath(os.environ.get("AGY_BRAIN_DIR") or os.path.expanduser("~/.gemini/antigravity-cli/brain")); d=os.path.join(b,bid,".system_generated","swarm");
if not os.path.isdir(d): print(json.dumps({"exists":False})); sys.exit(0)
def rf(n,m,tl):
 p=os.path.join(d,n)
 if not os.path.isfile(p): return ""
 sz=os.path.getsize(p)
 with open(p,"rb") as f:
  if tl and sz>m:
   f.seek(sz-m); raw=f.read(m); i=raw.find(b"\n"); return raw[i+1:].decode("utf-8","replace") if i>=0 else raw.decode("utf-8","replace")
  return f.read(m).decode("utf-8","replace")
print(json.dumps({"exists":True,"swarm":rf("swarm.json",262144,False),"members":rf("members.json",262144,False),"plan":rf("plan.json",262144,False),"board":rf("board.jsonl",2097152,True)}))' %s`,
			shellQuote(cleanID),
		)
	}
	stdout, err := r.runSSH(ctx, cmdStr, 6*time.Second)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(stdout) == "" {
		return &SwarmState{HasSwarm: false, ConversationID: cleanID, Members: []SwarmMember{}, Posts: []SwarmBoardPost{}}, nil
	}
	var env struct {
		Exists  bool   `json:"exists"`
		Swarm   string `json:"swarm"`
		Members string `json:"members"`
		Plan    string `json:"plan"`
		Board   string `json:"board"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		return nil, err
	}
	if !env.Exists {
		return &SwarmState{HasSwarm: false, ConversationID: cleanID, Members: []SwarmMember{}, Posts: []SwarmBoardPost{}}, nil
	}
	return parseSwarmState(cleanID, []byte(env.Swarm), []byte(env.Members), []byte(env.Plan), []byte(env.Board), afterSeq), nil
}
