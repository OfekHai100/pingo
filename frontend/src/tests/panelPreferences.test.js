/**
 * Tests that panel layout preferences (minimized / multi-row) are scoped per
 * user so two users viewing the same dashboard retain independent layouts.
 *
 * These tests exercise the key logic directly without mounting the full
 * Panel.vue component (which has complex dependencies).  They verify the
 * localStorage key schema and the isolation contract.
 */
import { describe, it, expect, beforeEach, afterEach } from 'vitest'

// ── Key derivation helpers (mirrors Panel.vue logic) ─────────────────────────

function minimizedKey(userId, dashboardId) {
  return `pingo:v2:minimized-panels:${userId}:${dashboardId}`
}

function multiRowKey(userId, dashboardId) {
  return `pingo:v2:wide-panels:${userId}:${dashboardId}`
}

function loadMinimized(userId, dashboardId, existingPanelIds) {
  let stored = []
  try {
    stored = JSON.parse(localStorage.getItem(minimizedKey(userId, dashboardId)) || '[]')
  } catch { stored = [] }
  return new Set(stored.filter(id => existingPanelIds.has(id)))
}

function saveMinimized(userId, dashboardId, panelSet) {
  localStorage.setItem(minimizedKey(userId, dashboardId), JSON.stringify([...panelSet]))
}

function loadMultiRow(userId, dashboardId, existingPanelIds, minimized) {
  let stored = []
  try {
    stored = JSON.parse(localStorage.getItem(multiRowKey(userId, dashboardId)) || '[]')
  } catch { stored = [] }
  return new Set(stored.filter(id => existingPanelIds.has(id) && !minimized.has(id)))
}

function saveMultiRow(userId, dashboardId, panelSet) {
  localStorage.setItem(multiRowKey(userId, dashboardId), JSON.stringify([...panelSet]))
}

// ── Tests ─────────────────────────────────────────────────────────────────────

const DASHBOARD_ID = 7
const PANEL_A = 101
const PANEL_B = 102
const EXISTING = new Set([PANEL_A, PANEL_B])

const USER_ALICE = 1
const USER_BOB   = 2

describe('panel preference key scoping', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => localStorage.clear())

  it('uses distinct localStorage keys for different users', () => {
    expect(minimizedKey(USER_ALICE, DASHBOARD_ID)).not.toBe(minimizedKey(USER_BOB, DASHBOARD_ID))
    expect(multiRowKey(USER_ALICE, DASHBOARD_ID)).not.toBe(multiRowKey(USER_BOB, DASHBOARD_ID))
  })

  it('keys include both user ID and dashboard ID', () => {
    const key = minimizedKey(USER_ALICE, DASHBOARD_ID)
    expect(key).toContain(String(USER_ALICE))
    expect(key).toContain(String(DASHBOARD_ID))
  })

  it('unscoped legacy key format is never used', () => {
    const key = minimizedKey(USER_ALICE, DASHBOARD_ID)
    // Old format was dashboard-minimized-panels:{id}
    expect(key).not.toMatch(/^dashboard-minimized-panels:/)
  })
})

describe('two users viewing the same dashboard have independent layouts', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => localStorage.clear())

  it('alice minimizing a panel does not affect bob', () => {
    // Alice minimizes panel A
    const aliceMinimized = new Set([PANEL_A])
    saveMinimized(USER_ALICE, DASHBOARD_ID, aliceMinimized)

    // Bob loads the same dashboard — his state is untouched (empty)
    const bobMinimized = loadMinimized(USER_BOB, DASHBOARD_ID, EXISTING)

    expect(bobMinimized.has(PANEL_A)).toBe(false)
    expect(bobMinimized.size).toBe(0)
  })

  it('bob expanding a panel to multi-row does not affect alice', () => {
    // Bob puts panel B in multi-row mode
    const bobMultiRow = new Set([PANEL_B])
    saveMultiRow(USER_BOB, DASHBOARD_ID, bobMultiRow)

    // Alice loads — her multi-row state is still empty
    const aliceMultiRow = loadMultiRow(USER_ALICE, DASHBOARD_ID, EXISTING, new Set())

    expect(aliceMultiRow.has(PANEL_B)).toBe(false)
  })

  it('each user can have a completely different layout simultaneously', () => {
    // Alice: panel A minimized, panel B multi-row
    saveMinimized(USER_ALICE, DASHBOARD_ID, new Set([PANEL_A]))
    saveMultiRow(USER_ALICE, DASHBOARD_ID, new Set([PANEL_B]))

    // Bob: nothing minimized, panel A multi-row
    saveMinimized(USER_BOB, DASHBOARD_ID, new Set())
    saveMultiRow(USER_BOB, DASHBOARD_ID, new Set([PANEL_A]))

    const aliceMin = loadMinimized(USER_ALICE, DASHBOARD_ID, EXISTING)
    const aliceMR  = loadMultiRow(USER_ALICE, DASHBOARD_ID, EXISTING, aliceMin)
    const bobMin   = loadMinimized(USER_BOB, DASHBOARD_ID, EXISTING)
    const bobMR    = loadMultiRow(USER_BOB, DASHBOARD_ID, EXISTING, bobMin)

    expect(aliceMin.has(PANEL_A)).toBe(true)
    expect(aliceMR.has(PANEL_B)).toBe(true)
    expect(aliceMR.has(PANEL_A)).toBe(false) // Panel A is minimized for Alice, not multi-row

    expect(bobMin.size).toBe(0)
    expect(bobMR.has(PANEL_A)).toBe(true)
    expect(bobMR.has(PANEL_B)).toBe(false)
  })

  it('saving alice preferences does not overwrite bob preferences', () => {
    saveMinimized(USER_BOB, DASHBOARD_ID, new Set([PANEL_B]))

    // Alice saves a fresh state
    saveMinimized(USER_ALICE, DASHBOARD_ID, new Set([PANEL_A]))

    // Bob's entry is still intact
    const bobMin = loadMinimized(USER_BOB, DASHBOARD_ID, EXISTING)
    expect(bobMin.has(PANEL_B)).toBe(true)
    expect(bobMin.has(PANEL_A)).toBe(false)
  })

  it('panels deleted from the dashboard are pruned from stored preferences', () => {
    saveMinimized(USER_ALICE, DASHBOARD_ID, new Set([PANEL_A, PANEL_B]))

    // Dashboard is reloaded without panel B (e.g. it was deleted by the owner)
    const existingNow = new Set([PANEL_A])
    const aliceMin = loadMinimized(USER_ALICE, DASHBOARD_ID, existingNow)

    expect(aliceMin.has(PANEL_A)).toBe(true)
    expect(aliceMin.has(PANEL_B)).toBe(false)
  })
})
