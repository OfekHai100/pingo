export function createRequestAbortManager() {
  const controllers = new Map()

  function begin(key = 'default', options = {}) {
    const { replace = true } = options
    if (replace) {
      abort(key)
    }

    const controller = new AbortController()
    controllers.set(key, controller)
    return controller
  }

  function isCurrent(key, controller) {
    return controllers.get(key) === controller && !controller.signal.aborted
  }

  function clear(key, controller) {
    if (controllers.get(key) === controller) {
      controllers.delete(key)
    }
  }

  function abort(key) {
    const controller = controllers.get(key)
    if (!controller) return

    controller.abort()
    controllers.delete(key)
  }

  function abortAll() {
    controllers.forEach((controller) => controller.abort())
    controllers.clear()
  }

  return {
    begin,
    isCurrent,
    clear,
    abort,
    abortAll,
  }
}

export function isAbortError(error) {
  return error?.code === 'ERR_CANCELED' ||
    error?.name === 'CanceledError' ||
    error?.name === 'AbortError'
}
