/**
 * Regression test: disconnect() (called on logout) used to remove the
 * 'storage' event listener, so a subsequent login from another browser tab
 * (which writes a new token to the shared localStorage and fires a 'storage'
 * event) would never be noticed by this tab — nothing was listening anymore,
 * and nothing else ever re-attaches the listener after logout. This tab
 * would stay disconnected until a full page reload.
 */
import { describe, it, expect, beforeEach, vi } from 'vitest'
import websocketService from '../services/websocket'

describe('WebSocketService — cross-tab login after logout', () => {
  beforeEach(() => {
    // The service is a module-level singleton shared across this test file;
    // reset its listener/connection bookkeeping between tests.
    websocketService.removeStorageListener()
    websocketService.socket = null
    websocketService.isConnected = false
    websocketService.isConnecting = false
    websocketService.shouldReconnect = true
    window.localStorage.clear()
  })

  it('keeps the storage listener attached after disconnect (logout)', () => {
    websocketService.addStorageListener()
    expect(websocketService.storageListener).not.toBeNull()

    websocketService.disconnect()

    expect(websocketService.storageListener).not.toBeNull()
  })

  it('reacts to a cross-tab login after disconnect by attempting to reconnect', () => {
    websocketService.addStorageListener()
    websocketService.disconnect()

    const connectSpy = vi.spyOn(websocketService, 'connect').mockImplementation(() => {})

    // Simulate another tab logging in: it writes a new token and the browser
    // fires a 'storage' event in every other same-origin tab, including this one.
    window.localStorage.setItem('token', 'fake.jwt.token')
    window.dispatchEvent(new StorageEvent('storage', { key: 'token', newValue: 'fake.jwt.token' }))

    expect(connectSpy).toHaveBeenCalled()
  })

  it('still disconnects on a cross-tab logout (storage event with no newValue)', () => {
    websocketService.addStorageListener()

    const disconnectSpy = vi.spyOn(websocketService, 'disconnect')

    window.localStorage.removeItem('token')
    window.dispatchEvent(new StorageEvent('storage', { key: 'token', newValue: null }))

    expect(disconnectSpy).toHaveBeenCalled()
  })
})
