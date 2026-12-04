<script lang="ts">
  import { onMount, onDestroy } from 'svelte'
  import Layout from '../components/layout/Layout.svelte'
  import MarketDayPanel from '../components/scheduler/MarketDayPanel.svelte'
  import {
    fetchSchedulerStatus,
    triggerDailyCloseRun,
    triggerSREvaluationRun,
    triggerCorporateActionSyncRun,
    triggerStockSymbolSyncRun,
    triggerDelistingReconcileRun,
    type JobName,
    type SchedulerJob,
  } from '../lib/api/scheduler'
  import { ApiError } from '../lib/api/client'

  const REFRESH_MS = 15000

  // 顏色語意：text-rise=#e74c3c(紅) / text-fall=#2ecc71(綠)，是台股「漲紅跌綠」的行情色。
  // 作業層的錯誤與失敗數屬於警示，一律用 text-rise（紅），不要照行情語意用 text-fall。
  const jobLabel: Record<string, string> = {
    pre_market: '盤前初始化',
    intraday: '盤中分K',
    daily_close: '收盤後結算',
    // 沒有自己的 cron，跟著 daily_close 在 RunDailyClose 尾端跑，但寫獨立的 job_runs。
    // 與 sr_evaluation（模型驗證）不同：這支只驗既有 zone 是否仍然成立。
    sr_zone_verify: 'SR Zone 收盤驗證',
    chip_daily_sync: '籌碼日結同步',
    stock_symbol_sync: '股票主檔同步',
    sr_evaluation: 'SR Zone 驗證',
    corporate_action_sync: '公司行動與股價還原',
    evaluation_universe_sync: '評估標的池同步',
    // 沒有自己的 cron，跟著 evaluation_universe_sync 在回補之後跑，但寫獨立的 job_runs。
    // **狀態對照表不動**：它的 partial 沿用既有語意（見 statusLabel），
    // 只是多了兩種成因——「驗不了」與「確認上游有缺漏」。
    candle_gap_detection: '日 K 缺漏偵測',
    // 平日兩輪（預設 20:30／23:00，T-093），差別只在籌碼：20:30 拿到的是前一日籌碼（FinMind 法人／融資券晚間才發布），
    // 23:00 那輪晚於 22:00 的籌碼採集，才有當日的。兩輪站在同一根 K 棒上。
    sr_analysis: 'SR 分析（前一日籌碼）',
    sr_analysis_chip: 'SR 分析（當日籌碼）',
    // ⚠️ **只補官方的終止上市日期並對帳**，不決定是否仍上市——那是「股票主檔同步」的權責。
    // 標籤刻意不寫「下市同步」，避免被讀成它會把股票標成下市。
    delisting_reconcile: '終止上市對帳',
  }

  const statusLabel: Record<string, string> = {
    running: '執行中',
    success: '成功',
    partial: '部分失敗',
    failed: '失敗',
    // process 在該輪結束前被中斷（部署重啟、OOM、crash），由後端啟動時回收。
    // **與 failed 分開**：failed 是「跑了但全軍覆沒」，中斷是「沒跑完、結果未知」，
    // 已完成的部分仍然有效，要不要補跑是不同的判斷（見 docs/api-reference.md）。
    aborted: '已中斷',
    skipped: '已跳過',
    never_run: '尚未執行',
    // 排程未註冊（config 關閉、或相依未注入）。與 never_run 分開：
    // 前者是「刻意沒開」，後者是「該跑卻沒跑過」。
    disabled: '未啟用',
  }

  const statusClass: Record<string, string> = {
    running: 'bg-blue-900/40 text-blue-400',
    success: 'bg-green-900/40 text-green-400',
    partial: 'bg-yellow-900/40 text-yellow-400',
    failed: 'bg-red-900/40 text-red-400',
    aborted: 'bg-orange-900/40 text-orange-400',
    skipped: 'bg-gray-700/60 text-gray-400',
    never_run: 'bg-gray-700/60 text-gray-400',
    disabled: 'bg-gray-800/60 text-gray-500',
  }

  const dotClass: Record<string, string> = {
    running: 'bg-blue-400',
    success: 'bg-green-400',
    partial: 'bg-yellow-400',
    failed: 'bg-red-400',
    aborted: 'bg-orange-400',
    skipped: 'bg-gray-500',
    never_run: 'bg-gray-500',
    disabled: 'bg-gray-600',
  }

  let jobs: SchedulerJob[] = []
  let loading = true
  let error = ''
  let timer: ReturnType<typeof setInterval>

  let triggering: Partial<Record<JobName, boolean>> = {}
  let triggerMessage: Partial<Record<JobName, string>> = {}
  let triggerError: Partial<Record<JobName, string>> = {}

  onMount(async () => {
    await load()
    timer = setInterval(load, REFRESH_MS)
  })

  onDestroy(() => clearInterval(timer))

  async function load() {
    if (jobs.length === 0) loading = true
    error = ''
    try {
      jobs = await fetchSchedulerStatus()
    } catch {
      error = '載入排程狀態失敗'
    } finally {
      loading = false
    }
  }

  async function runDailyClose() {
    triggering = { ...triggering, daily_close: true }
    triggerError = { ...triggerError, daily_close: '' }
    triggerMessage = { ...triggerMessage, daily_close: '' }
    try {
      const res = await triggerDailyCloseRun()
      triggerMessage = { ...triggerMessage, daily_close: res.message ?? '已在背景重新觸發' }
      setTimeout(load, 1500)
    } catch {
      triggerError = { ...triggerError, daily_close: '觸發失敗，請稍後再試' }
    } finally {
      triggering = { ...triggering, daily_close: false }
    }
  }

  // 主檔同步與還原同步的手動入口也是**同步取得所有權**（cron、手動與自動重跑共用一個），
  // 已有一輪在跑時後端回 409——與對帳相同，要與觸發失敗分開顯示。
  async function runStockSymbolSync() {
    triggering = { ...triggering, stock_symbol_sync: true }
    triggerError = { ...triggerError, stock_symbol_sync: '' }
    triggerMessage = { ...triggerMessage, stock_symbol_sync: '' }
    try {
      const res = await triggerStockSymbolSyncRun()
      triggerMessage = { ...triggerMessage, stock_symbol_sync: res.message ?? '已在背景重新觸發' }
      setTimeout(load, 1500)
    } catch (e) {
      triggerError = {
        ...triggerError,
        stock_symbol_sync:
          e instanceof ApiError && e.status === 409
            ? '已有一輪主檔同步在執行中，請稍後再試'
            : '觸發失敗，請稍後再試',
      }
    } finally {
      triggering = { ...triggering, stock_symbol_sync: false }
    }
  }

  async function runSREvaluation() {
    triggering = { ...triggering, sr_evaluation: true }
    triggerError = { ...triggerError, sr_evaluation: '' }
    triggerMessage = { ...triggerMessage, sr_evaluation: '' }
    try {
      const res = await triggerSREvaluationRun()
      triggerMessage = { ...triggerMessage, sr_evaluation: res.message ?? '已在背景重新觸發' }
      setTimeout(load, 1500)
    } catch {
      triggerError = { ...triggerError, sr_evaluation: '觸發失敗，請稍後再試' }
    } finally {
      triggering = { ...triggering, sr_evaluation: false }
    }
  }

  async function runCorporateActionSync() {
    triggering = { ...triggering, corporate_action_sync: true }
    triggerError = { ...triggerError, corporate_action_sync: '' }
    triggerMessage = { ...triggerMessage, corporate_action_sync: '' }
    try {
      const res = await triggerCorporateActionSyncRun()
      triggerMessage = { ...triggerMessage, corporate_action_sync: res.message ?? '已在背景重新觸發' }
      setTimeout(load, 1500)
    } catch (e) {
      triggerError = {
        ...triggerError,
        corporate_action_sync:
          e instanceof ApiError && e.status === 409
            ? '已有一輪還原同步在執行中，請稍後再試'
            : '觸發失敗，請稍後再試',
      }
    } finally {
      triggering = { ...triggering, corporate_action_sync: false }
    }
  }

  // 併發時後端**同步**回 409（cron 或另一次手動觸發正在跑）。
  // **與觸發失敗分開顯示**：混在一起會讓使用者以為功能壞了而一直重按，
  // 實際上那是「已經有一輪在跑」這個正常結果。
  async function runDelistingReconcile() {
    triggering = { ...triggering, delisting_reconcile: true }
    triggerError = { ...triggerError, delisting_reconcile: '' }
    triggerMessage = { ...triggerMessage, delisting_reconcile: '' }
    try {
      const res = await triggerDelistingReconcileRun()
      triggerMessage = { ...triggerMessage, delisting_reconcile: res.message ?? '已在背景觸發' }
    } catch (e) {
      triggerError = {
        ...triggerError,
        delisting_reconcile:
          e instanceof ApiError && e.status === 409
            ? '已有一輪對帳在執行中，請稍後再試'
            : '觸發失敗，請稍後再試',
      }
    } finally {
      triggering = { ...triggering, delisting_reconcile: false }
    }
  }

  function formatTime(ts?: string): string {
    if (!ts) return '—'
    return new Date(ts).toLocaleString('zh-TW', { hour12: false })
  }
</script>

<Layout>
  <div class="max-w-4xl mx-auto">
    <div class="flex items-center justify-between mb-4">
      <h1 class="text-white font-semibold">排程監控</h1>
      <button
        class="text-xs text-muted hover:text-white px-3 py-1.5 border border-border rounded-lg transition-colors"
        on:click={load}
      >
        重新整理
      </button>
    </div>

    <!-- 交易日與臨時休市的手動設定（I-139） -->
    <MarketDayPanel />

    {#if error}
      <p class="text-rise text-sm mb-4">{error}</p>
    {/if}

    {#if loading}
      <div class="bg-panel border border-border rounded-xl px-5 py-8 text-center text-muted text-sm">
        載入中...
      </div>
    {:else}
      <div class="grid gap-4">
        {#each jobs as job (job.job_name)}
          <div class="bg-panel border border-border rounded-xl px-5 py-4">
            <div class="flex items-center justify-between mb-3">
              <div class="flex items-center gap-2">
                <h2 class="text-white font-medium text-sm">{jobLabel[job.job_name] ?? job.job_name}</h2>
                <span class="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-xs font-medium
                  {statusClass[job.status] ?? 'bg-gray-700/60 text-gray-400'}">
                  <span class="w-1.5 h-1.5 rounded-full {dotClass[job.status] ?? 'bg-gray-500'}"></span>
                  {statusLabel[job.status] ?? job.status}
                </span>
              </div>
              {#if job.stale}
                <span class="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-xs font-medium bg-red-900/40 text-red-400">
                  ⚠ 已延遲未執行
                </span>
              {/if}
            </div>

            <div class="grid grid-cols-2 sm:grid-cols-4 gap-3 text-xs">
              <div>
                <p class="text-muted mb-1">開始時間</p>
                <p class="text-white font-mono">{formatTime(job.started_at)}</p>
              </div>
              <div>
                <p class="text-muted mb-1">結束時間</p>
                <p class="text-white font-mono">{formatTime(job.finished_at)}</p>
              </div>
              <div>
                <p class="text-muted mb-1">股票數</p>
                <p class="text-white">{job.symbols_total}</p>
              </div>
              <div>
                <p class="text-muted mb-1">失敗數</p>
                <p class={job.symbols_failed > 0 ? 'text-rise' : 'text-white'}>{job.symbols_failed}</p>
              </div>
            </div>

            {#if job.error}
              <!-- I-142：success 也可能帶 error 文字（daily_close 的 stale_candle：沒有當天日 K 而未評估的標的，⛔ 不是失敗）。
                   成功時用一般色、標成附註，⛔ 不用失敗的紅字，免得被誤讀成失敗。 -->
              {#if job.status === 'success'}
                <p class="text-muted text-xs mt-3 font-mono break-all">附註：{job.error}</p>
              {:else}
                <p class="text-rise text-xs mt-3 font-mono break-all">{job.error}</p>
              {/if}
            {/if}

            {#if job.job_name === 'daily_close'}
              <div class="mt-3 pt-3 border-t border-border">
                <button
                  class="bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-white text-xs font-medium px-4 py-1.5 rounded-lg transition-colors"
                  disabled={triggering.daily_close}
                  on:click={runDailyClose}
                >
                  {triggering.daily_close ? '觸發中...' : '手動重拉當日資料'}
                </button>
                <p class="text-muted text-xs mt-2">
                  若收盤後拉到 0 筆（FinMind 當天日K還沒發布），可用此按鈕稍後重拉，不用等隔天盤前自動回補。
                </p>
                {#if triggerMessage.daily_close}
                  <p class="text-green-400 text-xs mt-2">{triggerMessage.daily_close}</p>
                {/if}
                {#if triggerError.daily_close}
                  <p class="text-rise text-xs mt-2">{triggerError.daily_close}</p>
                {/if}
              </div>
            {/if}

            {#if job.job_name === 'stock_symbol_sync'}
              <div class="mt-3 pt-3 border-t border-border">
                <button
                  class="bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-white text-xs font-medium px-4 py-1.5 rounded-lg transition-colors"
                  disabled={triggering.stock_symbol_sync}
                  on:click={runStockSymbolSync}
                >
                  {triggering.stock_symbol_sync ? '觸發中...' : '手動同步股票主檔'}
                </button>
                <p class="text-muted text-xs mt-2">
                  從 TWSE ISIN 重新抓上市與上櫃有價證券清單，更新 watchlist 使用的主檔與是否仍上市狀態。
                </p>
                {#if triggerMessage.stock_symbol_sync}
                  <p class="text-green-400 text-xs mt-2">{triggerMessage.stock_symbol_sync}</p>
                {/if}
                {#if triggerError.stock_symbol_sync}
                  <p class="text-rise text-xs mt-2">{triggerError.stock_symbol_sync}</p>
                {/if}
              </div>
            {/if}

            {#if job.job_name === 'sr_evaluation'}
              <div class="mt-3 pt-3 border-t border-border">
                <button
                  class="bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-white text-xs font-medium px-4 py-1.5 rounded-lg transition-colors"
                  disabled={triggering.sr_evaluation}
                  on:click={runSREvaluation}
                >
                  {triggering.sr_evaluation ? '觸發中...' : '手動執行 SR 驗證'}
                </button>
                <p class="text-muted text-xs mt-2">
                  依 backend 的 sr_evaluation 設定執行 evaluation 或 decision replay，結果會寫入 evaluation jobs 與 regression results。
                </p>
                {#if triggerMessage.sr_evaluation}
                  <p class="text-green-400 text-xs mt-2">{triggerMessage.sr_evaluation}</p>
                {/if}
                {#if triggerError.sr_evaluation}
                  <p class="text-rise text-xs mt-2">{triggerError.sr_evaluation}</p>
                {/if}
              </div>
            {/if}

            {#if job.job_name === 'corporate_action_sync'}
              <div class="mt-3 pt-3 border-t border-border">
                <button
                  class="bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-white text-xs font-medium px-4 py-1.5 rounded-lg transition-colors"
                  disabled={triggering.corporate_action_sync}
                  on:click={runCorporateActionSync}
                >
                  {triggering.corporate_action_sync ? '觸發中...' : '手動執行還原同步'}
                </button>
                <p class="text-muted text-xs mt-2">
                  抓取分割與除權息事件並重算股價還原係數。排程為平日 06:30；
                  剛部署完想立即驗證時用這個入口。重算是冪等的，重複觸發不會累積誤差。
                </p>
                {#if triggerMessage.corporate_action_sync}
                  <p class="text-green-400 text-xs mt-2">{triggerMessage.corporate_action_sync}</p>
                {/if}
                {#if triggerError.corporate_action_sync}
                  <p class="text-rise text-xs mt-2">{triggerError.corporate_action_sync}</p>
                {/if}
              </div>
            {/if}

            {#if job.job_name === 'delisting_reconcile'}
              <div class="mt-3 pt-3 border-t border-border">
                <button
                  class="bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-white text-xs font-medium px-4 py-1.5 rounded-lg transition-colors"
                  disabled={triggering.delisting_reconcile}
                  on:click={runDelistingReconcile}
                >
                  {triggering.delisting_reconcile ? '觸發中...' : '手動執行終止上市對帳'}
                </button>
                <p class="text-muted text-xs mt-2">
                  抓 TWSE 終止上市名單，補上官方的終止上市日期並與主檔對帳。
                  排程預設關閉且需要當日股票主檔同步已成功；名單比上次少時整輪會失敗，
                  確認來源真的變少要用 API 的 accept_shrink 參數人工核可。
                  <span class="text-white">不會</span>把任何股票標成下市——是否仍上市由主檔同步決定。
                </p>
                {#if triggerMessage.delisting_reconcile}
                  <p class="text-green-400 text-xs mt-2">{triggerMessage.delisting_reconcile}</p>
                {/if}
                {#if triggerError.delisting_reconcile}
                  <p class="text-rise text-xs mt-2">{triggerError.delisting_reconcile}</p>
                {/if}
              </div>
            {/if}
          </div>
        {/each}
      </div>
    {/if}

    <p class="text-muted text-xs mt-3">
      每 {REFRESH_MS / 1000} 秒自動刷新一次；「已延遲未執行」代表該排程超過預期間隔沒有新的執行紀錄。
    </p>
  </div>
</Layout>
