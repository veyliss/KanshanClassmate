const paths = {
  search: 'M15.5 15.5 21 21M18 10.5a7.5 7.5 0 1 1-15 0 7.5 7.5 0 0 1 15 0Z',
  home: 'M3 11 12 3l9 8M5 10v10h5v-6h4v6h5V10',
  route: 'M5 8a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5Zm0 0v4a3 3 0 0 0 3 3h7a3 3 0 0 1 0 6h-4M19 3v8m-3-5 3-3 3 3',
  book: 'M12 5v15m0-15C9 3 5 3 2.5 4.2V19c3-1 6-1 9.5 1 3.5-2 6.5-2 9.5-1V4.2C19 3 15 3 12 5Z',
  growth: 'M3 18.5h18M4 15l5-5 4 3 7-8m-5 0h5v5',
  memory: 'M6 3h12a1 1 0 0 1 1 1v16a1 1 0 0 1-1 1H6a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Zm2 0v18m3-13h5m-5 4h4',
  calendar: 'M5 5h14a1.5 1.5 0 0 1 1.5 1.5v13A1.5 1.5 0 0 1 19 21H5a1.5 1.5 0 0 1-1.5-1.5v-13A1.5 1.5 0 0 1 5 5Zm3-2v4m8-4v4M4 10h16',
  pencil: 'm14 5 5 5M4 20l1-6L16 3a2 2 0 0 1 3 0l2 2a2 2 0 0 1 0 3L10 19l-6 1Z',
  compass: 'M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0Zm-5-4-2.5 5.5L8 16l2.5-5.5L16 8Z',
  flag: 'M5 21V4c4-4 8 4 14 0v9c-6 4-10-4-14 0',
  clock: 'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0ZM12 7v5l3 2',
  hand: 'M8 12V5a1.5 1.5 0 0 1 3 0v5-7a1.5 1.5 0 0 1 3 0v7-5a1.5 1.5 0 0 1 3 0v6-3a1.5 1.5 0 0 1 3 0v7a6 6 0 0 1-6 6h-2a5 5 0 0 1-4.2-2.3L4 13a1.5 1.5 0 0 1 2.4-1.8L8 13',
  outfit: 'm4 10 2-4 4-2a2 2 0 0 0 4 0l4 2 2 4-3 2-1-2v10H8V10l-1 2-3-2Z',
  sparkles: 'm10 3 1.8 5.2L17 10l-5.2 1.8L10 17l-1.8-5.2L3 10l5.2-1.8L10 3Zm8 11 1 3 3 1-3 1-1 3-1-3-3-1 3-1 1-3Z',
  layers: 'm12 3 9 5-9 5-9-5 9-5ZM3 12l9 5 9-5M3 16l9 5 9-5',
  code: 'm8 7-5 5 5 5m8-10 5 5-5 5m-3-14-2 18',
  network: 'M8 6h8M6 8v8m12-8v8M8 18h8M4 4h4v4H4zm12 0h4v4h-4zM4 16h4v4H4zm12 0h4v4h-4z',
  footprints: 'M7 3c-2 0-3.3 3-3 6l.5 3 4-.5 1-3C10 5.5 9.5 3 7 3Zm-2.5 12 4-.5.2 2.3c.2 2.4-3.5 2.8-3.9.5l-.3-2.3Zm12-7c2 0 3.3 3 3 6l-.5 3-4-.5-1-3C13.5 10.5 14 8 16.5 8Zm2.2 12-3.8-.5-.2 1c-.2 2.3 3.5 2.7 3.9.5l.1-1Z',
  trash: 'M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7',
  sliders: 'M3 7h4m6 0h8M3 17h9m6 0h3M7 7a3 3 0 1 0 6 0 3 3 0 1 0-6 0Zm5 10a3 3 0 1 0 6 0 3 3 0 1 0-6 0Z',
  arrowRight: 'M4 12h15m-6-6 6 6-6 6',
  arrowUp: 'M12 20V4m-6 6 6-6 6 6',
  chevronRight: 'm9 5 7 7-7 7',
  chevronDown: 'm5 9 7 7 7-7',
  check: 'm4 12 5 5L20 6',
  copy: 'M8 7V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v12h-4M5 8h10a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V9a1 1 0 0 1 1-1Z',
  plus: 'M12 4v16M4 12h16',
  x: 'm6 6 12 12M18 6 6 18',
  chat: 'M21 11a8 8 0 0 1-8 8H9l-6 3 1-6a8 8 0 0 1 7-13h2a8 8 0 0 1 8 8Z',
  cup: 'M3 8h13v5a6 6 0 0 1-6 6H9a6 6 0 0 1-6-6V8Zm13 1h2a3 3 0 0 1 0 6h-2M3 22h16M7 2v3m4-3v3',
} as const

export type IconName = keyof typeof paths

export function Icon({ name, size = 20 }: { name: IconName; size?: number }) {
  return <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor"
    strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <path d={paths[name]} />
  </svg>
}
