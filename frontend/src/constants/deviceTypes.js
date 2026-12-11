// Canonical device type list, shared by device forms (Panel.vue), the JSON
// import validator (App.vue), and topology nodes (TopologyEditor.vue). `value`
// is the exact string stored/sent to the backend; `key` is the i18n suffix
// under device.types.*.
export const DEVICE_TYPE_OPTIONS = [
  { value: 'Router', key: 'router' },
  { value: 'Switch', key: 'switch' },
  { value: 'Firewall', key: 'firewall' },
  { value: 'Server', key: 'server' },
  { value: 'End Device', key: 'endDevice' },
]

export const DEVICE_TYPE_VALUES = new Set(DEVICE_TYPE_OPTIONS.map(opt => opt.value))
