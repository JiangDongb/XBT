import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { motion } from 'framer-motion';
import { 
  ChevronLeft, 
  Plus, 
  Trash2, 
  UserPlus, 
  Upload, 
  Search,
  Shield,
  Loader2,
  X
} from 'lucide-react';
import toast from 'react-hot-toast';
import client from '../api/client';
import type { ApiResponse, WhitelistItem } from '../types';

const Whitelist = () => {
  const navigate = useNavigate();
  const [list, setList] = useState<WhitelistItem[]>([]);
  const [isLoading, setIsLoading] = useState(true);
  const [search, setSearch] = useState('');
  
  const [showAddModal, setShowAddModal] = useState(false);
  const [showBatchModal, setShowBatchModal] = useState(false);
  
  const [newMobile, setNewMobile] = useState('');
  const [batchMobiles, setBatchMobiles] = useState('');
  const [isSubmitting, setIsSubmitting] = useState(false);

  const fetchList = async () => {
    setIsLoading(true);
    try {
      const response = await client.get<ApiResponse<WhitelistItem[]>>('/admin/whitelist/users');
      setList(response.data.data);
    } catch (error: any) {
      toast.error(error.message || '获取白名单失败');
    } finally {
      setIsLoading(false);
    }
  };

  useEffect(() => {
    fetchList();
  }, []);

  const handleAdd = async () => {
    if (!newMobile) return;
    setIsSubmitting(true);
    try {
      await client.post('/admin/whitelist/users', { mobile: newMobile });
      toast.success('已添加');
      setShowAddModal(false);
      setNewMobile('');
      fetchList();
    } catch (error: any) {
      toast.error(error.message || '添加失败');
    } finally {
      setIsSubmitting(false);
    }
  };

  const handleBatchAdd = async () => {
    if (!batchMobiles) return;
    setIsSubmitting(true);
    try {
      await client.post('/admin/whitelist/users/import', { mobiles: batchMobiles });
      toast.success('批量同步成功');
      setShowBatchModal(false);
      setBatchMobiles('');
      fetchList();
    } catch (error: any) {
      toast.error(error.message || '导入失败');
    } finally {
      setIsSubmitting(false);
    }
  };

  const handleDelete = async (id: number, mobile: string) => {
    if (!confirm(`确定要删除 ${mobile} 吗？`)) return;
    try {
      await client.delete(`/admin/whitelist/users/${id}`);
      toast.success('已删除');
      fetchList();
    } catch (error: any) {
      toast.error(error.message || '删除失败');
    }
  };

  // ---- 自动签到星期设置(管理员) ----
  const WEEK_LABELS = ['一', '二', '三', '四', '五', '六', '日'];
  const [autoDays, setAutoDays] = useState<number[]>([]);
  const [autoStatus, setAutoStatus] = useState<any>(null);
  const [savingDays, setSavingDays] = useState(false);

  const loadAutoStatus = async () => {
    try {
      const res = await client.get<ApiResponse<any>>('/auto/status');
      setAutoStatus(res.data.data);
      setAutoDays(res.data.data?.days || []);
    } catch { /* 非关键路径, 忽略 */ }
  };

  useEffect(() => { loadAutoStatus(); }, []);

  const toggleDay = async (day: number) => {
    const next = autoDays.includes(day)
      ? autoDays.filter(d => d !== day)
      : [...autoDays, day].sort((a, b) => a - b);
    if (next.length === 0) { toast.error('至少要留一天'); return; }
    setSavingDays(true);
    try {
      await client.put('/admin/auto/days', { days: next });
      setAutoDays(next);
      await loadAutoStatus();
      toast.success('已保存');
    } catch (error: any) {
      toast.error(error.message || '保存失败');
    } finally {
      setSavingDays(false);
    }
  };
  // ---- 待人工签到(手势码/签到码) ----
  const [pendingList, setPendingList] = useState<any[]>([]);
  const [codeInputs, setCodeInputs] = useState<Record<number, string>>({});
  const [submittingId, setSubmittingId] = useState<number | null>(null);

  const loadPending = async () => {
    try {
      const res = await client.get<ApiResponse<any[]>>('/admin/auto/pending');
      setPendingList(res.data.data || []);
    } catch { /* 忽略 */ }
  };

  useEffect(() => {
    loadPending();
    const timer = setInterval(loadPending, 30000);
    return () => clearInterval(timer);
  }, []);

  const submitManual = async (item: any) => {
    const code = (codeInputs[item.activity_id] || '').trim();
    setSubmittingId(item.activity_id);
    try {
      const res = await client.post<ApiResponse<any>>('/admin/auto/manual', {
        activity_id: item.activity_id,
        sign_code: code,
      });
      const sum = res.data.data;
      toast.success(`已执行：成功 ${sum?.executed ?? 0} / 已签 ${sum?.already_signed ?? 0} / 失败 ${sum?.failed ?? 0}`);
      setCodeInputs(prev => ({ ...prev, [item.activity_id]: '' }));
      await loadPending();
      await loadAutoStatus();
    } catch (error: any) {
      toast.error(error.message || '执行失败');
    } finally {
      setSubmittingId(null);
    }
  };
  const filteredList = list.filter(item => 
    item.mobile_masked.includes(search)
  );

  return (
    <div className="h-full flex flex-col bg-slate-50 relative overflow-hidden">
      <div className="bg-white sticky top-0 z-30 border-b border-slate-100 px-4 h-[calc(80px+var(--sat))] pt-[var(--sat)] flex items-center justify-between shrink-0">
        <div className="flex items-center">
          <button onClick={() => navigate(-1)} className="p-2 -ml-2 text-slate-600 hover:bg-slate-50 rounded-lg">
            <ChevronLeft size={24} />
          </button>
          <h2 className="ml-2 font-bold text-slate-900 text-lg">白名单管理</h2>
        </div>
        <div className="flex space-x-1">
          <motion.button 
            whileTap={{ scale: 0.92 }}
            onClick={() => setShowBatchModal(true)}
            className="p-2 text-blue-600 hover:bg-blue-50 rounded-lg"
            title="批量导入"
          >
            <Upload size={20} />
          </motion.button>
          <motion.button 
            whileTap={{ scale: 0.92 }}
            onClick={() => setShowAddModal(true)}
            className="p-2 text-blue-600 hover:bg-blue-50 rounded-lg"
            title="添加单个"
          >
            <Plus size={24} />
          </motion.button>
        </div>
      </div>

      <div className="flex-1 overflow-y-auto p-4 pb-[calc(40px+var(--sab))] custom-scrollbar">
                  <div className="mb-5 rounded-2xl bg-white border border-slate-100 shadow-sm p-4">
            <div className="flex items-center justify-between mb-2">
              <p className="text-sm font-bold text-slate-800">自动签到星期</p>
              <span className="text-[11px] text-slate-400">
                {autoStatus?.enabled ? (autoStatus.window ? `${autoStatus.window} ${autoStatus.phase === 'end' ? '签退' : '签到'}扫描中` : '等待上课时间窗') : '未启用'}
              </span>
            </div>
            <div className="flex gap-1.5">
              {WEEK_LABELS.map((label, idx) => {
                const day = idx + 1;
                const active = autoDays.includes(day);
                return (
                  <button
                    key={day}
                    disabled={savingDays}
                    onClick={() => toggleDay(day)}
                    className={`flex-1 h-9 rounded-xl text-xs font-bold transition-colors ${active ? 'bg-blue-600 text-white' : 'bg-slate-100 text-slate-500 hover:bg-slate-200'} disabled:opacity-60`}
                  >
                    {label}
                  </button>
                );
              })}
            </div>
            <p className="mt-2 text-[11px] text-slate-400 leading-relaxed">
              默认周一~周五；调休周末上课时把周六/周日点亮即可，改完立即生效并写入数据库。
              {autoStatus?.next_window ? ` 下次扫描：${autoStatus.next_window}` : ''}
            </p>
          </div>          {pendingList.length > 0 && (
            <div className="mb-5 rounded-2xl bg-amber-50 border border-amber-200 p-4">
              <p className="text-sm font-bold text-amber-900 mb-2">待人工签到（{pendingList.length}）</p>
              <div className="space-y-3">
                {pendingList.map(item => {
                  const typeLabel = item.sign_type === 3 ? '手势' : item.sign_type === 5 ? '签到码' : item.sign_type === 2 ? '二维码' : '其他';
                  const needCode = item.sign_type === 3 || item.sign_type === 5;
                  return (
                    <div key={item.activity_id} className="rounded-xl bg-white border border-amber-100 p-3">
                      <div className="flex items-center justify-between mb-1.5">
                        <p className="text-sm font-semibold text-slate-800 truncate max-w-[60%]">{item.name}</p>
                        <span className="text-[11px] px-1.5 py-0.5 rounded-md bg-amber-100 text-amber-700">{typeLabel}</span>
                      </div>
                      {needCode ? (
                        <div className="flex gap-2">
                          <input
                            value={codeInputs[item.activity_id] || ''}
                            onChange={e => setCodeInputs(prev => ({ ...prev, [item.activity_id]: e.target.value }))}
                            placeholder={item.sign_type === 3 ? '手势码, 如 14789' : '签到码, 如 1234'}
                            className="flex-1 h-9 px-3 rounded-xl bg-slate-50 border border-slate-200 text-sm outline-none focus:border-blue-400"
                          />
                          <button
                            disabled={submittingId === item.activity_id}
                            onClick={() => submitManual(item)}
                            className="h-9 px-3 rounded-xl bg-blue-600 text-white text-xs font-bold disabled:opacity-60"
                          >
                            {submittingId === item.activity_id ? '执行中' : '执行'}
                          </button>
                        </div>
                      ) : (
                        <p className="text-[11px] text-slate-500">二维码签到现在页处理：去扫码页扫老师投屏的码</p>
                      )}
                    </div>
                  );
                })}
              </div>
            </div>
          )}<div className="relative mb-6">
          <Search className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" size={18} />
          <input
            type="text"
            placeholder="搜索手机号..."
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            className="w-full pl-10 pr-4 py-3 bg-white border border-slate-100 rounded-xl focus:ring-2 focus:ring-blue-500 outline-none transition-all shadow-sm"
          />
        </div>

        {isLoading ? (
          <div className="space-y-3">
            {[1, 2, 3, 4, 5].map(i => <div key={i} className="h-16 bg-slate-50 rounded-2xl animate-pulse" />)}
          </div>
        ) : (
          <div className="space-y-2">
            {filteredList.map((item) => (
              <div 
                key={item.id}
                className="flex items-center justify-between p-4 bg-white border border-slate-100 rounded-2xl shadow-sm"
              >
                <div className="flex items-center space-x-3">
                  <div className={`w-10 h-10 rounded-xl flex items-center justify-center ${item.permission >= 2 ? 'bg-orange-100 text-orange-600' : 'bg-blue-100 text-blue-600'}`}>
                    {item.permission >= 2 ? <Shield size={20} /> : <UserPlus size={20} />}
                  </div>
                  <div>
                    <div className="font-bold text-slate-900">{item.mobile_masked}</div>
                    <div className="text-xs text-slate-500">
                      {item.permission >= 2 ? '管理员' : '普通用户'}
                    </div>
                  </div>
                </div>
                {item.permission < 2 && (
                  <button 
                    onClick={() => handleDelete(item.id, item.mobile_masked)}
                    className="p-2 text-slate-300 hover:text-red-500 transition-colors"
                  >
                    <Trash2 size={18} />
                  </button>
                )}
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Add Modal */}
      {showAddModal && (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-6 bg-black/40 backdrop-blur-sm">
          <div className="bg-white w-full max-w-sm rounded-3xl p-6 shadow-2xl">
            <div className="flex justify-between items-center mb-6">
              <h3 className="text-xl font-bold">添加用户</h3>
              <button onClick={() => setShowAddModal(false)}><X size={20} /></button>
            </div>
            <div className="space-y-4">
              <div>
                <label className="text-xs text-slate-500 ml-1">手机号</label>
                <input
                  type="tel"
                  value={newMobile}
                  onChange={(e) => setNewMobile(e.target.value)}
                  className="w-full p-4 bg-slate-50 border border-slate-200 rounded-2xl outline-none focus:ring-2 focus:ring-blue-500"
                  placeholder="13800000000"
                />
              </div>
              <motion.button
                whileTap={{ scale: 0.92 }}
                onClick={handleAdd}
                disabled={isSubmitting}
                className="w-full py-4 bg-blue-600 text-white font-bold rounded-2xl shadow-lg disabled:opacity-50"
              >
                {isSubmitting ? <Loader2 className="animate-spin mx-auto" /> : '确认添加'}
              </motion.button>
            </div>
          </div>
        </div>
      )}

      {/* Batch Modal */}
      {showBatchModal && (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-6 bg-black/40 backdrop-blur-sm">
          <div className="bg-white w-full max-w-sm rounded-3xl p-6 shadow-2xl">
            <div className="flex justify-between items-center mb-6">
              <h3 className="text-xl font-bold">批量导入</h3>
              <button onClick={() => setShowBatchModal(false)}><X size={20} /></button>
            </div>
            <div className="space-y-4">
              <p className="text-xs text-slate-500">支持换行、逗号、空格分隔手机号</p>
              <textarea
                value={batchMobiles}
                onChange={(e) => setBatchMobiles(e.target.value)}
                className="w-full h-40 p-4 bg-slate-50 border border-slate-200 rounded-2xl outline-none focus:ring-2 focus:ring-blue-500 resize-none"
                placeholder="13800000001&#10;13800000002,13800000003"
              />
              <motion.button
                whileTap={{ scale: 0.92 }}
                onClick={handleBatchAdd}
                disabled={isSubmitting}
                className="w-full py-4 bg-blue-600 text-white font-bold rounded-2xl shadow-lg disabled:opacity-50"
              >
                {isSubmitting ? <Loader2 className="animate-spin mx-auto" /> : '开始导入'}
              </motion.button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};

export default Whitelist;
