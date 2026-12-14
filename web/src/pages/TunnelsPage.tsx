import React, { useEffect, useState } from 'react';
import { Edit2, GitBranch, Plus, Trash2 } from 'lucide-react';
import { apiFetch } from '../api';
import { confirmDialog, toast } from '../components/Feedback';
import { Modal } from '../components/Modal';
import { Select } from '../components/Select';
import { Topbar } from '../components/Topbar';
import { NodeItem, Tunnel } from '../types';
import { ThemeMode } from '../App';

interface Props {
  isAdmin: boolean;
  topbar: {
    theme: ThemeMode;
    onToggleTheme: () => void;
    onOpenMenu: () => void;
  };
}

export const TunnelsPage: React.FC<Props> = ({ isAdmin, topbar }) => {
  const [tunnels, setTunnels] = useState<Tunnel[]>([]);
  const [nodes, setNodes] = useState<NodeItem[]>([]);
  const [error, setError] = useState('');
  const [open, setOpen] = useState(false);
  const [editing, setEditing] = useState<Tunnel | null>(null);

  const [name, setName] = useState('');
  const [engine, setEngine] = useState<Tunnel['engine']>('auto');
  const [type, setType] = useState(1);
  const [protocol, setProtocol] = useState<Tunnel['protocol']>('both');
  const [flowMode, setFlowMode] = useState(2);
  const [trafficRatio, setTrafficRatio] = useState(1.0);
  const [inNodeId, setInNodeId] = useState(0);
  const [outNodeId, setOutNodeId] = useState(0);
  const [listenAddr, setListenAddr] = useState('0.0.0.0');
  const [interfaceName, setInterfaceName] = useState('');
  const [fecEnabled, setFecEnabled] = useState(false);
  const [fecDataShards, setFecDataShards] = useState(10);
  const [fecParityShards, setFecParityShards] = useState(3);
  const [fecEncrypt, setFecEncrypt] = useState(false);
  const [mux, setMux] = useState(true);
  const [outPort, setOutPort] = useState('');

  const load = async () => {
    try {
      const [tData, nData] = await Promise.all([
        apiFetch<Tunnel[]>('/api/v1/tunnels'),
        apiFetch<NodeItem[]>('/api/v1/nodes'),
      ]);
      setTunnels(tData || []);
      setNodes(nData || []);
    } catch (err: any) {
      setError(err.message);
    }
  };

  useEffect(() => {
    load();
  }, []);

  // Direct tunnels are created automatically with each node; this page only manages cross-node tunnels.
  const customTunnels = tunnels.filter((t) => t.type === 2);
  const exitOptions = nodes.filter((n) => n.id !== inNodeId);
  const changeEntry = (id: number) => {
    setInNodeId(id);
    if (outNodeId === id || !outNodeId) setOutNodeId(nodes.find((n) => n.id !== id)?.id || 0);
  };

  const nodeName = (id: number) => nodes.find((n) => n.id === id)?.name || `#${id}`;

  const openCreate = () => {
    setEditing(null);
    setName('');
    setEngine('auto');
    setType(2);
    setProtocol('both');
    setFlowMode(2);
    setTrafficRatio(1.0);
    setInNodeId(nodes[0]?.id || 0);
    setOutNodeId(nodes[1]?.id || nodes[0]?.id || 0);
    setListenAddr('0.0.0.0');
    setInterfaceName('');
    setFecEnabled(false);
    setFecDataShards(10);
    setFecParityShards(3);
    setFecEncrypt(false);
    setMux(true);
    setOutPort('');
    setOpen(true);
  };

  const openEdit = (t: Tunnel) => {
    setEditing(t);
    setName(t.name);
    setEngine(t.engine);
    setType(t.type);
    setProtocol(t.protocol);
    setFlowMode(t.flow_mode);
    setTrafficRatio(t.traffic_ratio);
    setInNodeId(t.in_node_id);
    setOutNodeId(t.out_node_id);
    setListenAddr(t.listen_addr);
    setInterfaceName(t.interface_name);
    setFecEnabled(Boolean(t.fec_enabled));
    setFecDataShards(t.fec_data_shards || 10);
    setFecParityShards(t.fec_parity_shards || 3);
    setFecEncrypt(Boolean(t.fec_encrypt));
    setMux(Boolean(t.mux));
    setOutPort(t.out_port ? String(t.out_port) : '');
    setOpen(true);
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    if (type === 2 && (!outNodeId || outNodeId === inNodeId)) {
      setError('入口与出口必须选择不同的节点');
      return;
    }
    try {
      const payload = {
        name,
        engine: type === 2 ? 'userspace' : engine,
        type,
        protocol,
        flow_mode: flowMode,
        traffic_ratio: Number(trafficRatio),
        in_node_id: Number(inNodeId),
        out_node_id: type === 2 ? Number(outNodeId) : 0,
        listen_addr: listenAddr,
        interface_name: interfaceName,
        fec_enabled: type === 2 ? fecEnabled : false,
        fec_data_shards: Number(fecDataShards) || 10,
        fec_parity_shards: Number(fecParityShards) || 3,
        fec_encrypt: type === 2 && fecEnabled ? fecEncrypt : false,
        mux: type === 2 && fecEnabled ? mux : false,
        out_port: type === 2 && fecEnabled && mux && outPort.trim() !== '' ? Number(outPort) : 0,
      };
      if (editing) {
        await apiFetch(`/api/v1/tunnels/${editing.id}`, {
          method: 'PUT',
          body: JSON.stringify(payload),
        });
        toast('隧道已更新', 'ok');
      } else {
        await apiFetch('/api/v1/tunnels', {
          method: 'POST',
          body: JSON.stringify(payload),
        });
        toast('隧道已创建', 'ok');
      }
      setOpen(false);
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleDelete = async (id: number) => {
    const ok = await confirmDialog({
      title: '删除隧道',
      message: '确认删除该隧道？关联此隧道的转发规则需先删除或迁移。',
      confirmText: '确认删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/v1/tunnels/${id}`, { method: 'DELETE' });
      toast('隧道已删除', 'ok');
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  return (
    <>
      <Topbar
        title="隧道"
        subtitle="直连转发已随节点自动创建；这里可自由组合入口与出口节点，建立 TLS / FEC 加密隧道"
        actions={
          isAdmin ? (
            <button onClick={openCreate} className="af-btn af-btn-lime">
              <Plus className="h-3.5 w-3.5" /> 新建隧道
            </button>
          ) : null
        }
        {...topbar}
      />

      <main className="flex-1 px-3.5 sm:px-5 md:px-10 py-5 md:py-6 space-y-4 max-w-[1760px] w-full mx-auto">
        {error && <div className="af-alert err">{error}</div>}

        {customTunnels.length > 0 ? (
          <div className="af-table-wrap">
            <table className="af-table">
              <thead>
                <tr>
                  <th>名称</th>
                  <th>模式</th>
                  <th>转发引擎</th>
                  <th>协议</th>
                  <th>路径</th>
                  <th>计费倍率</th>
                  {isAdmin && <th className="text-right">操作</th>}
                </tr>
              </thead>
              <tbody>
                {customTunnels.map((t) => (
                  <tr key={t.id} className={t.status === 1 ? 'rs-ok' : 'rs-off'}>
                    <td>
                      <span className="font-semibold text-[13px]">{t.name}</span>
                    </td>
                    <td>
                      <div className="flex items-center gap-1.5">
                        <span className={`af-badge ${t.type === 1 ? 'slate' : 'warn'}`}>
                          {t.type === 1 ? '直连' : t.fec_enabled ? 'FEC 隧道' : 'TLS 隧道'}
                        </span>
                        {t.type === 2 && t.fec_enabled && (
                          <span className="af-badge ok mono">
                            {t.fec_data_shards || 10}+{t.fec_parity_shards || 3} · {t.fec_encrypt ? 'AES' : '明文'}
                          </span>
                        )}
                        {t.type === 2 && t.fec_enabled && (
                          <span className={`af-badge mono ${t.mux ? 'ok' : 'slate'}`} title={t.mux ? '多条规则共用同一个出口端口' : '每条规则各占一个出口端口（旧模式）'}>
                            {t.mux ? `复用 :${t.out_port}` : '独立端口'}
                          </span>
                        )}
                      </div>
                    </td>
                    <td>
                      <span className="mono text-[12px]">{t.engine}</span>
                    </td>
                    <td>
                      <span className="mono text-[11.5px] uppercase">{t.protocol}</span>
                    </td>
                    <td className="text-[12.5px]">
                      {t.type === 1
                        ? nodeName(t.in_node_id)
                        : `${nodeName(t.in_node_id)} → ${nodeName(t.out_node_id)}`}
                    </td>
                    <td>
                      <span className="mono text-[12px] tnum" style={{ color: 'var(--text-dim)' }}>
                        {t.flow_mode === 1 ? '单向' : '双向'} ×{t.traffic_ratio}
                      </span>
                    </td>
                    {isAdmin && (
                      <td className="text-right whitespace-nowrap">
                        <button onClick={() => openEdit(t)} className="af-icon-btn" title="编辑">
                          <Edit2 className="h-3.5 w-3.5" />
                        </button>
                        <button
                          onClick={() => handleDelete(t.id)}
                          className="af-icon-btn af-icon-btn-err"
                          title="删除"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <div className="af-card py-14 px-6 flex flex-col items-center justify-center text-center">
            <div
              className="w-12 h-12 flex items-center justify-center border rounded-[3px] mb-3"
              style={{ borderColor: 'var(--border)', background: 'var(--bg-soft)', color: 'var(--text-faint)' }}
            >
              <GitBranch className="h-5 w-5" strokeWidth={1.6} />
            </div>
            <p className="text-[13px] max-w-md leading-relaxed" style={{ color: 'var(--text-faint)' }}>
              暂无跨节点隧道。直连转发已随节点自动提供，如需入口→出口加密或 FEC 中转，请创建一条隧道。
            </p>
            {isAdmin && (
              <button onClick={openCreate} className="af-btn af-btn-lime af-btn-sm mt-4">
                <Plus className="h-3.5 w-3.5" /> 新建隧道
              </button>
            )}
          </div>
        )}
      </main>

      <Modal open={open} title={editing ? '编辑隧道' : '新建隧道'} onClose={() => setOpen(false)}>
        <form onSubmit={handleSave} className="space-y-4">
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
              隧道名称
            </label>
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
              placeholder="例如：日本→美西 FEC"
              className="af-input"
            />
          </div>

          <div className="grid grid-cols-1 gap-3">
            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
                协议
              </label>
              <Select
                value={protocol}
                onChange={(v) => setProtocol(v as Tunnel['protocol'])}
                options={[
                  { value: 'both', label: 'TCP + UDP' },
                  { value: 'tcp', label: '仅 TCP' },
                  { value: 'udp', label: '仅 UDP' },
                ]}
              />
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
                入口节点
              </label>
              <Select
                value={inNodeId}
                onChange={(v) => changeEntry(Number(v))}
                options={nodes.map((n) => ({
                  value: n.id,
                  label: `${n.name} (${n.server_ip})`,
                }))}
              />
            </div>

            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
                出口节点
              </label>
              <Select
                value={outNodeId}
                onChange={(v) => setOutNodeId(Number(v))}
                options={exitOptions.map((n) => ({
                  value: n.id,
                  label: `${n.name} (${n.server_ip})`,
                }))}
              />
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
                计费方式
              </label>
              <Select
                value={flowMode}
                onChange={(v) => setFlowMode(Number(v))}
                options={[
                  { value: 2, label: '双向流量' },
                  { value: 1, label: '单向流量' },
                ]}
              />
            </div>
            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
                流量倍率
              </label>
              <input
                type="number"
                step="0.1"
                min="0.1"
                value={trafficRatio}
                onChange={(e) => setTrafficRatio(Number(e.target.value))}
                className="af-input mono tnum"
              />
            </div>
          </div>

          {type === 2 && (
            <div
              className="p-3.5 border space-y-3"
              style={{
                background: 'var(--bg-soft)',
                borderColor: 'var(--border)',
                borderRadius: 'var(--radius)',
              }}
            >
              <label className="flex items-center justify-between gap-3 cursor-pointer">
                <div>
                  <div className="text-[12.5px] font-semibold">启用 FEC 前向纠错 (KCP + Reed-Solomon)</div>
                  <div className="text-[11px]" style={{ color: 'var(--text-faint)' }}>
                    在高丢包/跨区链路通过冗余分片直接恢复丢包，降低重传卡顿
                  </div>
                </div>
                <input
                  type="checkbox"
                  checked={fecEnabled}
                  onChange={(e) => setFecEnabled(e.target.checked)}
                  className="w-4 h-4 accent-[var(--signal)] cursor-pointer"
                />
              </label>

              {fecEnabled && (
                <div className="grid grid-cols-2 gap-3 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
                  <div>
                    <label className="block text-[11.5px] mb-1" style={{ color: 'var(--text-dim)' }}>
                      数据分片 (Data Shards)
                    </label>
                    <input
                      type="number"
                      min={1}
                      max={128}
                      value={fecDataShards}
                      onChange={(e) => setFecDataShards(Number(e.target.value))}
                      className="af-input mono tnum"
                    />
                  </div>
                  <div>
                    <label className="block text-[11.5px] mb-1" style={{ color: 'var(--text-dim)' }}>
                      冗余纠错分片 (Parity Shards)
                    </label>
                    <input
                      type="number"
                      min={1}
                      max={128}
                      value={fecParityShards}
                      onChange={(e) => setFecParityShards(Number(e.target.value))}
                      className="af-input mono tnum"
                    />
                  </div>
                  <div className="col-span-2">
                    <label className="block text-[11.5px] mb-1" style={{ color: 'var(--text-dim)' }}>
                      加密方式
                    </label>
                    <Select
                      value={fecEncrypt ? 'aes256' : 'none'}
                      onChange={(v) => setFecEncrypt(v === 'aes256')}
                      options={[
                        { value: 'none', label: '无加密（纯 FEC · 海外中转推荐）' },
                        { value: 'aes256', label: 'AES-256 加密（防 QoS / 过墙）' },
                      ]}
                    />
                  </div>
                  <div className="col-span-2 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
                    <label className="flex items-center justify-between gap-3 cursor-pointer">
                      <div>
                        <div className="text-[12.5px] font-semibold">多路复用：所有规则共用一个出口端口</div>
                        <div className="text-[11px]" style={{ color: 'var(--text-faint)' }}>
                          玩家断开后出口立即释放连接，不再残留；需要入口和出口节点的 agent ≥ 1.1.0
                        </div>
                      </div>
                      <input
                        type="checkbox"
                        checked={mux}
                        onChange={(e) => setMux(e.target.checked)}
                        className="w-4 h-4 accent-[var(--signal)] cursor-pointer"
                      />
                    </label>
                    {mux && editing && !editing.mux && (
                      <div className="af-alert mt-2 text-[11.5px]">
                        转换为复用端口：该隧道上已有的转发规则会自动迁移到一个共用的出口端口，迁移瞬间这些规则的连接会断开重连一次。
                      </div>
                    )}
                    {mux && (
                      <div className="mt-2">
                        <label className="block text-[11.5px] mb-1" style={{ color: 'var(--text-dim)' }}>
                          出口端口（UDP，留空则自动分配）
                        </label>
                        <input
                          type="number"
                          min={1}
                          max={65535}
                          value={outPort}
                          onChange={(e) => setOutPort(e.target.value)}
                          placeholder="自动"
                          className="af-input mono tnum"
                        />
                      </div>
                    )}
                  </div>
                </div>
              )}
            </div>
          )}

          <div className="flex justify-end gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
            <button type="button" onClick={() => setOpen(false)} className="af-btn af-btn-outline">
              取消
            </button>
            <button type="submit" className="af-btn af-btn-lime">
              保存
            </button>
          </div>
        </form>
      </Modal>
    </>
  );
};
