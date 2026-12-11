import { defineStore } from 'pinia'
import apiService from '../services/api'
import { isAbortError, createRequestAbortManager } from '../utils/requestAbort'
import { translateApiError } from '../utils/apiErrors'

function throwIfAborted(signal) {
  if (!signal?.aborted) return
  const error = new Error('Request aborted')
  error.name = 'AbortError'
  throw error
}

// TopologyList and TopologyEditor are two independent pages that both use
// this store, but they load fundamentally different things (the whole list
// vs. one topology's detail) - they used to share a single loading/error
// pair. Since fetchTopologyById has no cancellation, navigating from the
// editor back to the list before its fetch finished let it resolve AFTER
// the list's own fetchTopologies() had already started, and its finally
// block would clear the (shared) loading flag - or, on failure, set the
// (shared) error - out from under the list page, which had no idea a load
// for a completely different page was still in flight. Splitting these
// per-page fields removes that cross-contamination entirely.
const requests = createRequestAbortManager()

export const useTopologyStore = defineStore('topology', {
  state: () => ({
    topologies: [],
    currentTopology: null,
    topologiesLoading: false,
    topologiesError: null,
    currentTopologyLoading: false,
    currentTopologyError: null,
  }),

  actions: {
    // The list endpoint returns bare rows (id/name/note only); enrich each with
    // node/edge/status counts via a per-topology detail fetch, the same N+1
    // pattern store/dashboard.js uses for its card grid.
    async fetchTopologies(options = {}) {
      const silent = Boolean(options.silent)
      const { signal } = options
      if (!silent) {
        this.topologiesLoading = true
        this.topologiesError = null
      }
      try {
        const response = await apiService.getTopologies({ signal })
        const topologies = Array.isArray(response.data) ? response.data : []

        const enriched = await Promise.all(topologies.map(async (topology) => {
          try {
            const detailResp = await apiService.getTopology(topology.id, { signal })
            throwIfAborted(signal)
            const nodes = Array.isArray(detailResp.data?.nodes) ? detailResp.data.nodes : []
            const edges = Array.isArray(detailResp.data?.edges) ? detailResp.data.edges : []
            const statusOf = (n) => n.linked_device ? n.linked_device.status : n.status
            return {
              ...topology,
              nodeCount: nodes.length,
              edgeCount: edges.length,
              upDevices: nodes.filter(n => statusOf(n) === 'UP').length,
              downDevices: nodes.filter(n => statusOf(n) === 'DOWN').length,
              flickeringDevices: nodes.filter(n => statusOf(n) === 'FLICKERING').length,
              loadFailed: false,
            }
          } catch (error) {
            if (isAbortError(error)) throw error
            return { ...topology, nodeCount: 0, edgeCount: 0, upDevices: 0, downDevices: 0, flickeringDevices: 0, loadFailed: true }
          }
        }))
        throwIfAborted(signal)

        this.topologies = enriched
      } catch (error) {
        if (isAbortError(error)) return
        if (silent) return
        this.topologiesError = translateApiError(error, 'שגיאה בטעינת הטופולוגיות')
        this.topologies = []
      } finally {
        if (!silent) this.topologiesLoading = false
      }
    },

    // Cancels any previous fetchTopologyById() still in flight before starting
    // a new one, so switching topologies quickly (or navigating away and back)
    // can never let an older, slower response overwrite a newer one's data.
    async fetchTopologyById(id, options = {}) {
      const silent = Boolean(options.silent)
      const controller = requests.begin('currentTopology')
      const signal = options.signal ?? controller.signal
      if (!silent) {
        this.currentTopologyLoading = true
        this.currentTopologyError = null
      }
      try {
        const response = await apiService.getTopology(id, { signal })
        if (!requests.isCurrent('currentTopology', controller)) return
        this.currentTopology = response.data || null
      } catch (error) {
        if (isAbortError(error) || !requests.isCurrent('currentTopology', controller)) return
        if (silent) return
        this.currentTopologyError = translateApiError(error, 'שגיאה בטעינת הטופולוגיה')
        this.currentTopology = null
      } finally {
        if (!silent && requests.isCurrent('currentTopology', controller)) {
          this.currentTopologyLoading = false
        }
        requests.clear('currentTopology', controller)
      }
    },

    async createTopology(name) {
      const response = await apiService.createTopology({ name })
      this.topologies.push(response.data)
      return response.data
    },

    async updateTopology(id, name) {
      const response = await apiService.updateTopology(id, { name })
      const idx = this.topologies.findIndex(t => t.id === id)
      if (idx !== -1) this.topologies[idx] = { ...this.topologies[idx], ...response.data }
      if (this.currentTopology?.id === id) this.currentTopology.name = response.data.name
      return response.data
    },

    async updateTopologyNote(id, note) {
      await apiService.updateTopologyNote(id, { note })
      if (this.currentTopology?.id === id) this.currentTopology.note = note || null
    },

    // Pins/unpins an auto-created topology against the backend's retention
    // cleanup. Harmless (but pointless) to call on a manually created one -
    // those are never purged regardless of this flag.
    async setTopologySaved(id, saved) {
      const response = await apiService.updateTopologySaved(id, saved)
      const idx = this.topologies.findIndex(t => t.id === id)
      if (idx !== -1) this.topologies[idx] = { ...this.topologies[idx], saved: response.data.saved }
      if (this.currentTopology?.id === id) this.currentTopology.saved = response.data.saved
      return response.data
    },

    // Runs the backend auto-wire trace and reloads the full topology
    // afterward - simplest way to pick up however many edges (and their
    // linked-device joins) it created without hand-merging a partial
    // response into currentTopology.
    async autoWireTopology(id) {
      const response = await apiService.autoWireTopology(id)
      if (this.currentTopology?.id === id) {
        await this.fetchTopologyById(id, { silent: true })
      }
      return response.data
    },

    async deleteTopology(id) {
      await apiService.deleteTopology(id)
      this.topologies = this.topologies.filter(t => t.id !== id)
      if (this.currentTopology?.id === id) this.currentTopology = null
    },

    async addNode(payload) {
      const response = await apiService.createTopologyNode(payload)
      if (this.currentTopology) {
        if (!Array.isArray(this.currentTopology.nodes)) this.currentTopology.nodes = []
        this.currentTopology.nodes.push(response.data)
      }
      this._reconcileIfLinked(payload.device_id)
      return response.data
    },

    async updateNode(id, payload) {
      const response = await apiService.updateTopologyNode(id, payload)
      this._replaceNode(id, response.data)
      this._reconcileIfLinked(payload.device_id)
      return response.data
    },

    // A newly linked node's live status is already joined into the create/
    // update response, but silently re-syncing the whole topology right after
    // guarantees the canvas matches exactly what a manual reload would show -
    // the same fetchTopologyById path - closing any gap without making the
    // user wait or refresh manually.
    _reconcileIfLinked(deviceId) {
      if (!deviceId || !this.currentTopology) return
      this.fetchTopologyById(this.currentTopology.id, { silent: true }).catch(() => {})
    },

    async updateNodePosition(id, x, y) {
      await apiService.updateTopologyNodePosition(id, { x, y })
      this._patchNode(id, { x, y })
    },

    async removeNode(id) {
      await apiService.deleteTopologyNode(id)
      if (this.currentTopology) {
        this.currentTopology.nodes = (this.currentTopology.nodes || []).filter(n => n.id !== id)
        this.currentTopology.edges = (this.currentTopology.edges || [])
          .filter(e => e.node_a_id !== id && e.node_b_id !== id)
      }
    },

    async addEdge(payload) {
      const response = await apiService.createTopologyEdge(payload)
      if (this.currentTopology) {
        if (!Array.isArray(this.currentTopology.edges)) this.currentTopology.edges = []
        this.currentTopology.edges.push(response.data)
      }
      return response.data
    },

    async updateEdge(id, payload) {
      await apiService.updateTopologyEdge(id, payload)
      const edge = (this.currentTopology?.edges || []).find(e => e.id === id)
      if (edge) {
        if ('label' in payload) edge.label = payload.label || null
        if ('label_size' in payload) edge.label_size = payload.label_size
      }
    },

    async updateEdgeEndpoint(id, payload) {
      await apiService.updateTopologyEdge(id, payload)
      const edge = (this.currentTopology?.edges || []).find(e => e.id === id)
      if (edge) Object.assign(edge, payload)
    },

    async removeEdge(id) {
      await apiService.deleteTopologyEdge(id)
      if (this.currentTopology) {
        this.currentTopology.edges = (this.currentTopology.edges || []).filter(e => e.id !== id)
      }
    },

    async addBlock(payload) {
      const response = await apiService.createTopologyBlock(payload)
      if (this.currentTopology) {
        if (!Array.isArray(this.currentTopology.blocks)) this.currentTopology.blocks = []
        this.currentTopology.blocks.push(response.data)
      }
      return response.data
    },

    async updateBlock(id, payload) {
      const response = await apiService.updateTopologyBlock(id, payload)
      const block = (this.currentTopology?.blocks || []).find(b => b.id === id)
      if (block) Object.assign(block, response.data)
      return response.data
    },

    async updateBlockGeometry(id, x, y, width, height) {
      await apiService.updateTopologyBlockGeometry(id, { x, y, width, height })
      const block = (this.currentTopology?.blocks || []).find(b => b.id === id)
      if (block) Object.assign(block, { x, y, width, height })
    },

    async removeBlock(id) {
      await apiService.deleteTopologyBlock(id)
      if (this.currentTopology) {
        this.currentTopology.blocks = (this.currentTopology.blocks || []).filter(b => b.id !== id)
      }
    },

    // Called from services/websocket.js on every device_status_change message,
    // regardless of which page is currently open - keeps any linked topology
    // node's status/quality live while its topology happens to be the open one.
    // Does NOT require linked_device to already be populated: a node whose
    // device_id is set but whose linked_device object hasn't landed yet (e.g.
    // a status event racing the node's own create/update response) must still
    // pick up the update instead of silently staying stale until a reload.
    updateLinkedDeviceStatus(deviceId, status, quality) {
      const nodes = this.currentTopology?.nodes
      if (!Array.isArray(nodes)) return
      const id = Number(deviceId)
      for (const node of nodes) {
        if (node.device_id !== id) continue
        if (!node.linked_device) node.linked_device = {}
        node.linked_device.status = status
        node.linked_device.quality = quality
      }
    },

    _patchNode(id, patch) {
      const node = (this.currentTopology?.nodes || []).find(n => n.id === id)
      if (node) Object.assign(node, patch)
    },

    _replaceNode(id, next) {
      const nodes = this.currentTopology?.nodes
      if (!Array.isArray(nodes)) return
      const idx = nodes.findIndex(n => n.id === id)
      if (idx !== -1) nodes[idx] = next
    },
  },
})
