// pickSaveHandle opens the browser's native "Save As" dialog (File System
// Access API — Chromium browsers only) so the user explicitly chooses where
// a downloaded file goes, instead of it silently landing in the default
// Downloads folder.
//
// Must be called synchronously within a user gesture (e.g. directly in a
// click handler) BEFORE any `await`, or Chrome rejects it for lacking user
// activation — that's why callers pick the destination first and fetch the
// file content afterward, not the other way around.
//
// Returns:
//   - a FileSystemFileHandle if the user picked a location
//   - null if the user cancelled the dialog (caller should abort, not error)
//   - undefined if the API isn't supported or the picker itself failed
//     (caller should fall back to downloadBlob)
export async function pickSaveHandle(suggestedName, mimeType, extension) {
  if (typeof window.showSaveFilePicker !== 'function') return undefined
  try {
    return await window.showSaveFilePicker({
      suggestedName,
      types: [{
        description: extension.toUpperCase(),
        accept: { [mimeType]: [`.${extension}`] },
      }],
    })
  } catch (err) {
    if (err?.name === 'AbortError') return null
    return undefined
  }
}

// writeBlobToHandle saves blob content to an already-obtained save handle.
export async function writeBlobToHandle(handle, blob) {
  const writable = await handle.createWritable()
  await writable.write(blob)
  await writable.close()
}

// downloadBlob triggers a classic anchor-based download: the browser's own
// configured behavior (default Downloads folder, or its own Save As prompt
// if the browser is set to always ask).
export function downloadBlob(blob, filename) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  URL.revokeObjectURL(url)
}

// reportFileBaseName turns a report job's title into a filesystem-safe
// download filename (falling back to the job ID for older jobs created
// before titles were auto-populated, or an explicitly blank title).
export function reportFileBaseName(job) {
  const title = (job?.title || '').trim()
  if (!title) return `report-${job?.id}`
  return title.replace(/[\\/:*?"<>|]/g, '-')
}
