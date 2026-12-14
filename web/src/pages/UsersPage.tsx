import React, { useEffect, useState } from 'react';
import { Check, Copy, Plus, Shield, Ticket, Trash2 } from 'lucide-react';
import { apiFetch, formatBytes } from '../api';
import { confirmDialog, toast } from '../components/Feedback';
import { Modal } from '../components/Modal';
import { Select } from '../components/Select';
import { Topbar } from '../components/Topbar';
import { NodeItem, RedeemCodeItem, SpeedLimit, User, UserNode } from '../types';
import { ThemeMode } from '../App';

interface Props {
  topbar: {
    theme: ThemeMode;
    onToggleTheme: () => void;
    onOpenMenu: () => void;
  };
}

export const UsersPage: React.FC<Props> = ({ topbar }) => {
  const [subTab, setSubTab] = useState<'users' | 'redeem'>('users');
  const [users, setUsers] = useState<User[]>([]);
  const [nodes, setNodes] = useState<NodeItem[]>([]);
  const [userNodes, setUserNodes] = useState<UserNode[]>([]);
  const [limits, setLimits] = useState<SpeedLimit[]>([]);
  const [codes, setCodes] = useState<RedeemCodeItem[]>([]);
  const [error, setError] = useState('');
  const [copiedCode, setCopiedCode] = useState('');

  const [createOpen, setCreateOpen] = useState(false);
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [flowGB, setFlowGB] = useState(100);
  const [maxForwards, setMaxForwards] = useState(10);

  const [grantOpen, setGrantOpen] = useState(false);
  const [grantUserId, setGrantUserId] = useState(0);
  const [grantNodeId, setGrantNodeId] = useState(0);
  const [grantLimitId, setGrantLimitId] = useState(0);
  const [grantFlowGB, setGrantFlowGB] = useState(100);

  const [genOpen, setGenOpen] = useState(false);
  const [rcName, setRcName] = useState('100GB 流量包');
  const [rcFlowGB, setRcFlowGB] = useState(100);
  const [rcDays, setRcDays] = useState(30);
  const [rcMaxFwd, setRcMaxFwd] = useState(5);
  const [rcNodeId, setRcNodeId] = useState(0);
  const [rcCount, setRcCount] = useState(1);

  const load = async () => {
    try {
      const [u, t, ut, sl, rc] = await Promise.all([
        apiFetch<User[]>('/api/v1/users'),
        apiFetch<NodeItem[]>('/api/v1/nodes'),
        apiFetch<UserNode[]>('/api/v1/user-nodes'),
        apiFetch<SpeedLimit[]>('/api/v1/speed-limits'),
        apiFetch<RedeemCodeItem[]>('/api/v1/redeem-codes'),
      ]);
      setUsers(u || []);
      setNodes(t || []);
      setUserNodes(ut || []);
      setLimits(sl || []);
      setCodes(rc || []);
    } catch (err: any) {
      setError(err.message);
    }
  };

  useEffect(() => {
    load();
  }, []);

  const handleCreateUser = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    try {
      await apiFetch('/api/v1/users', {
        method: 'POST',
        body: JSON.stringify({
          username,
          password,
          role: 1,
          flow_limit_bytes: flowGB > 0 ? flowGB * 1024 * 1024 * 1024 : 0,
          max_forwards: Number(maxForwards),
          flow_reset_day: 1,
        }),
      });
      setCreateOpen(false);
      setUsername('');
      setPassword('');
      toast('子用户已创建', 'ok');
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleGrantNode = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    try {
      await apiFetch('/api/v1/user-nodes', {
        method: 'POST',
        body: JSON.stringify({
          user_id: Number(grantUserId),
          node_id: Number(grantNodeId),
          speed_limit_id: Number(grantLimitId),
          max_forwards: 10,
          flow_limit_bytes: grantFlowGB > 0 ? grantFlowGB * 1024 * 1024 * 1024 : 0,
          flow_reset_day: 1,
        }),
      });
      setGrantOpen(false);
      toast('节点权限已授权', 'ok');
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleDeleteUser = async (id: number) => {
    const ok = await confirmDialog({
      title: '删除用户',
      message: '确认删除该用户及其所有转发规则？此操作不可恢复。',
      confirmText: '确认删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/v1/users/${id}`, { method: 'DELETE' });
      toast('用户已删除', 'ok');
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleRevokeUT = async (id: number) => {
    try {
      await apiFetch(`/api/v1/user-nodes/${id}`, { method: 'DELETE' });
      toast('已收回节点授权', 'ok');
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleGenerateCodes = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    try {
      await apiFetch('/api/v1/redeem-codes', {
        method: 'POST',
        body: JSON.stringify({
          name: rcName,
          flow_gb: Number(rcFlowGB),
          days: Number(rcDays),
          max_forwards: Number(rcMaxFwd),
          node_id: Number(rcNodeId),
          count: Number(rcCount),
        }),
      });
      setGenOpen(false);
      toast('兑换码已生成', 'ok');
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleDeleteCode = async (id: number) => {
    try {
      await apiFetch(`/api/v1/redeem-codes/${id}`, { method: 'DELETE' });
      toast('兑换码已删除', 'ok');
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const copyCode = (code: string) => {
    navigator.clipboard.writeText(code);
    setCopiedCode(code);
    toast('兑换码已复制', 'ok');
    setTimeout(() => setCopiedCode(''), 1200);
  };

  return (
    <>
      <Topbar
        title="用户与兑换码"
        subtitle="管理子用户账号配额、节点权限以及批量生成套餐兑换码"
        actions={
          subTab === 'users' ? (
            <button onClick={() => setCreateOpen(true)} className="af-btn af-btn-lime">
              <Plus className="h-3.5 w-3.5" /> 新建用户
            </button>
          ) : (
            <button onClick={() => setGenOpen(true)} className="af-btn af-btn-lime">
              <Ticket className="h-3.5 w-3.5" /> 生成兑换码
            </button>
          )
        }
        {...topbar}
      />

      <main className="flex-1 px-3.5 sm:px-5 md:px-10 py-5 md:py-6 space-y-4 max-w-[1760px] w-full mx-auto">
        {error && <div className="af-alert err">{error}</div>}

        <div className="flex items-center justify-between gap-3">
          <div className="af-seg">
            <button onClick={() => setSubTab('users')} className={subTab === 'users' ? 'active' : ''}>
              用户列表 ({users.length})
            </button>
            <button onClick={() => setSubTab('redeem')} className={subTab === 'redeem' ? 'active' : ''}>
              兑换码 ({codes.length})
            </button>
          </div>
        </div>

        {subTab === 'users' ? (
          <div className="af-table-wrap">
            <table className="af-table">
              <thead>
                <tr>
                  <th>用户名</th>
                  <th>角色</th>
                  <th>已用流量 / 限额</th>
                  <th>已授权节点</th>
                  <th className="text-right">操作</th>
                </tr>
              </thead>
              <tbody>
                {users.map((u) => {
                  const uts = userNodes.filter((x) => x.user_id === u.id);
                  return (
                    <tr key={u.id} className={u.status === 1 ? 'rs-ok' : 'rs-off'}>
                      <td className="font-semibold text-[13px]">{u.username}</td>
                      <td>
                        <span className={`af-badge ${u.role === 0 ? 'warn' : 'slate'}`}>
                          {u.role === 0 ? '管理员' : '普通用户'}
                        </span>
                      </td>
                      <td className="mono text-[12px] tnum">
                        {formatBytes(u.in_flow + u.out_flow)} /{' '}
                        {u.flow_limit_bytes > 0 ? formatBytes(u.flow_limit_bytes) : '不限'}
                      </td>
                      <td>
                        <div className="flex flex-wrap gap-1.5">
                          {uts.map((ut) => {
                            const tunName =
                              nodes.find((n) => n.id === ut.node_id)?.name || `#${ut.node_id}`;
                            return (
                              <span key={ut.id} className="af-badge">
                                {tunName}
                                <button
                                  onClick={() => handleRevokeUT(ut.id)}
                                  className="ml-1 opacity-60 hover:opacity-100 cursor-pointer"
                                  title="收回权限"
                                >
                                  ×
                                </button>
                              </span>
                            );
                          })}
                          {uts.length === 0 && (
                            <span className="text-[11.5px]" style={{ color: 'var(--text-faint)' }}>
                              {u.role === 0 ? '全权限' : '未授权'}
                            </span>
                          )}
                        </div>
                      </td>
                      <td className="text-right whitespace-nowrap">
                        {u.role === 0 ? (
                          <span className="mono text-[12px]" style={{ color: 'var(--text-faint)' }}>
                            —
                          </span>
                        ) : (
                          <div className="inline-flex items-center gap-1">
                            <button
                              onClick={() => {
                                setGrantUserId(u.id);
                                setGrantNodeId(nodes[0]?.id || 0);
                                setGrantLimitId(0);
                                setGrantOpen(true);
                              }}
                              className="af-btn af-btn-outline af-btn-sm"
                            >
                              <Shield className="h-3 w-3" /> 授权节点
                            </button>
                            <button
                              onClick={() => handleDeleteUser(u.id)}
                              className="af-icon-btn af-icon-btn-err"
                              title="删除"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </button>
                          </div>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        ) : (
          <div className="af-table-wrap">
            <table className="af-table">
              <thead>
                <tr>
                  <th>兑换码</th>
                  <th>套餐名称</th>
                  <th>额度 / 有效期</th>
                  <th>状态</th>
                  <th>使用者</th>
                  <th className="text-right">操作</th>
                </tr>
              </thead>
              <tbody>
                {codes.map((c) => (
                  <tr key={c.id} className={c.used_by === 0 ? 'rs-ok' : 'rs-off'}>
                    <td>
                      <button
                        type="button"
                        onClick={() => copyCode(c.code)}
                        className="mono text-[12.5px] font-semibold inline-flex items-center gap-1.5 hover:underline cursor-pointer"
                      >
                        {copiedCode === c.code ? (
                          <span style={{ color: 'var(--ok)' }} className="inline-flex items-center gap-1">
                            <Check className="h-3.5 w-3.5" /> 已复制
                          </span>
                        ) : (
                          <>
                            <Copy className="h-3 w-3 opacity-60" /> {c.code}
                          </>
                        )}
                      </button>
                    </td>
                    <td className="font-medium text-[13px]">{c.name}</td>
                    <td className="mono text-[12px] tnum">
                      +{c.flow_gb} GB · +{c.days} 天 · +{c.max_forwards} 规则
                    </td>
                    <td>
                      <span className={`af-badge ${c.used_by === 0 ? 'ok' : ''}`}>
                        <span className="af-dot" />
                        {c.used_by === 0 ? '未使用' : '已兑换'}
                      </span>
                    </td>
                    <td className="mono text-[12px]" style={{ color: 'var(--text-faint)' }}>
                      {c.used_by_name || '-'}
                    </td>
                    <td className="text-right">
                      <button
                        onClick={() => handleDeleteCode(c.id)}
                        className="af-icon-btn af-icon-btn-err"
                        title="删除"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </td>
                  </tr>
                ))}
                {codes.length === 0 && (
                  <tr>
                    <td colSpan={6} className="py-10 text-center" style={{ color: 'var(--text-faint)' }}>
                      暂无兑换码，点击右上角「生成兑换码」批量创建。
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        )}
      </main>

      <Modal open={createOpen} title="新建子用户" onClose={() => setCreateOpen(false)}>
        <form onSubmit={handleCreateUser} className="space-y-4">
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>用户名</label>
            <input value={username} onChange={(e) => setUsername(e.target.value)} required className="af-input" />
          </div>
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>密码 (至少 6 位)</label>
            <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} required minLength={6} className="af-input" />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>月流量上限 (GB, 0=不限)</label>
              <input type="number" value={flowGB} onChange={(e) => setFlowGB(Number(e.target.value))} min={0} className="af-input mono tnum" />
            </div>
            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>最大转发数</label>
              <input type="number" value={maxForwards} onChange={(e) => setMaxForwards(Number(e.target.value))} min={1} className="af-input mono tnum" />
            </div>
          </div>
          <div className="flex justify-end gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
            <button type="button" onClick={() => setCreateOpen(false)} className="af-btn af-btn-outline">取消</button>
            <button type="submit" className="af-btn af-btn-lime">创建</button>
          </div>
        </form>
      </Modal>

      <Modal open={grantOpen} title="授权用户节点" onClose={() => setGrantOpen(false)}>
        <form onSubmit={handleGrantNode} className="space-y-4">
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>选择节点</label>
            <Select
              value={grantNodeId}
              onChange={(v) => setGrantNodeId(Number(v))}
              options={nodes.map((n) => ({ value: n.id, label: n.name }))}
            />
          </div>
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>限速策略 (可选)</label>
            <Select
              value={grantLimitId}
              onChange={(v) => setGrantLimitId(Number(v))}
              options={[
                { value: 0, label: '不限速' },
                ...limits.map((l) => ({ value: l.id, label: `${l.name} (${l.speed_mbps} Mbps)` })),
              ]}
            />
          </div>
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>节点流量配额 (GB, 0=不限)</label>
            <input type="number" value={grantFlowGB} onChange={(e) => setGrantFlowGB(Number(e.target.value))} min={0} className="af-input mono tnum" />
          </div>
          <div className="flex justify-end gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
            <button type="button" onClick={() => setGrantOpen(false)} className="af-btn af-btn-outline">取消</button>
            <button type="submit" className="af-btn af-btn-lime">确认授权</button>
          </div>
        </form>
      </Modal>

      <Modal open={genOpen} title="生成兑换码" onClose={() => setGenOpen(false)}>
        <form onSubmit={handleGenerateCodes} className="space-y-4">
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>套餐名称</label>
            <input value={rcName} onChange={(e) => setRcName(e.target.value)} required className="af-input" />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>增加流量 (GB)</label>
              <input type="number" min={0} value={rcFlowGB} onChange={(e) => setRcFlowGB(Number(e.target.value))} className="af-input mono tnum" />
            </div>
            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>延长天数</label>
              <input type="number" min={0} value={rcDays} onChange={(e) => setRcDays(Number(e.target.value))} className="af-input mono tnum" />
            </div>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>增加规则上限</label>
              <input type="number" min={0} value={rcMaxFwd} onChange={(e) => setRcMaxFwd(Number(e.target.value))} className="af-input mono tnum" />
            </div>
            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>生成数量 (1-50)</label>
              <input type="number" min={1} max={50} value={rcCount} onChange={(e) => setRcCount(Number(e.target.value))} className="af-input mono tnum" />
            </div>
          </div>
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>附带授权节点 (可选)</label>
            <Select
              value={rcNodeId}
              onChange={(v) => setRcNodeId(Number(v))}
              options={[
                { value: 0, label: '不绑定节点' },
                ...nodes.map((n) => ({ value: n.id, label: n.name })),
              ]}
            />
          </div>
          <div className="flex justify-end gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
            <button type="button" onClick={() => setGenOpen(false)} className="af-btn af-btn-outline">取消</button>
            <button type="submit" className="af-btn af-btn-lime">立即生成</button>
          </div>
        </form>
      </Modal>
    </>
  );
};
