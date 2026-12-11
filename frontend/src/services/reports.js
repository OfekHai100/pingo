import axios from 'axios'

// All /api/report-jobs/* endpoints.
// The global axios interceptors (JWT auth) are set by api.js
// when it is imported first, which applies to this shared singleton too.

const reportService = {
  create:  (input, config = {}) => axios.post('/report-jobs', input, config),
  list:    (config = {}) => axios.get('/report-jobs', config),
  get:     (id, config = {}) => axios.get(`/report-jobs/${id}`, config),
  cancel:  (id, config = {}) => axios.post(`/report-jobs/${id}/cancel`, undefined, config),
  rerun:   (id, config = {}) => axios.post(`/report-jobs/${id}/rerun`, undefined, config),
  remove:  (id, config = {}) => axios.delete(`/report-jobs/${id}`, config),
  artifacts:        (id, config = {}) => axios.get(`/report-jobs/${id}/artifacts`, config),
  downloadArtifact: (jobId, artifactId, config = {}) =>
    axios.get(`/report-jobs/${jobId}/artifacts/${artifactId}/download`, { responseType: 'blob', ...config }),
  downloadZip: (jobIds, config = {}) =>
    axios.post('/report-jobs/download-zip', { job_ids: jobIds }, { responseType: 'blob', ...config }),
}

// All /api/report-schedules/* endpoints (recurring reports).
export const scheduleService = {
  create: (input, config = {}) => axios.post('/report-schedules', input, config),
  list:   (config = {}) => axios.get('/report-schedules', config),
  get:    (id, config = {}) => axios.get(`/report-schedules/${id}`, config),
  update: (id, patch, config = {}) => axios.patch(`/report-schedules/${id}`, patch, config),
  remove: (id, config = {}) => axios.delete(`/report-schedules/${id}`, config),
  pause:  (id, config = {}) => axios.post(`/report-schedules/${id}/pause`, undefined, config),
  resume: (id, config = {}) => axios.post(`/report-schedules/${id}/resume`, undefined, config),
}

const TERMINAL = new Set(['complete', 'partial', 'failed', 'cancelled'])

// pollJob polls a single job until it reaches a terminal state.
// onUpdate(job) is called after every successful fetch.
// Delay starts at initialDelay ms, doubles each poll up to maxDelay ms.
// Returns a stop() function that halts polling and aborts in-flight requests.
export function pollJob(jobId, onUpdate, {
  initialDelay = 2000,
  maxDelay = 30000,
  fetchFn = (id, cfg) => reportService.get(id, cfg),
} = {}) {
  let delay = initialDelay
  let timer = null
  let stopped = false
  const ac = new AbortController()

  async function tick() {
    if (stopped) return
    try {
      const res = await fetchFn(jobId, { signal: ac.signal })
      if (stopped) return
      const job = res.data
      onUpdate(job)
      if (!TERMINAL.has(job.status)) {
        delay = Math.min(delay * 2, maxDelay)
        timer = setTimeout(tick, delay)
      }
    } catch {
      if (!stopped) {
        delay = Math.min(delay * 2, maxDelay)
        timer = setTimeout(tick, delay)
      }
    }
  }

  timer = setTimeout(tick, delay)

  return function stop() {
    stopped = true
    ac.abort()
    if (timer != null) clearTimeout(timer)
  }
}

export default reportService
