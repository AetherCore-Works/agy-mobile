export type IconName =
  | 'menu'
  | 'plus'
  | 'terminal'
  | 'inbox'
  | 'outbox'
  | 'paperclip'
  | 'send'
  | 'mic'
  | 'settings'
  | 'search'
  | 'trash'
  | 'download'
  | 'refresh'
  | 'close'
  | 'shield'
  | 'zap'
  | 'eye'
  | 'power'
  | 'cpu'
  | 'cloud'
  | 'clipboard'
  | 'chevron-up'
  | 'chevron-down'
  | 'check'
  | 'alert'
  | 'file'
  | 'clock'
  | 'stop'
  | 'sun'
  | 'moon'
  | 'palette'
  | 'sparkles'
  | 'pin'
  | 'edit'
  | 'share'
  | 'columns'
  | 'compare'
  | 'tag'
  | 'link'
  | 'bell'
  | 'play'
  | 'lock'
  | 'thumbs-up'
  | 'thumbs-down'
  | 'trending-up'
  | 'git-branch'
  | 'minimize'
  | 'folder-plus'
  | 'gauge'
  | 'plug'
  | 'key'
  | 'file-code'
  | 'copy'
  | 'activity'
  | 'layers'
  | 'users'
  | 'message-circle';

export interface IconShape {
  tag: 'path' | 'circle' | 'rect' | 'line' | 'polyline' | 'polygon';
  attrs: Record<string, string | number>;
}

const ICONS: Record<IconName, IconShape[]> = {
  menu: [
    { tag: 'line', attrs: { x1: 4, y1: 6, x2: 20, y2: 6 } },
    { tag: 'line', attrs: { x1: 4, y1: 12, x2: 20, y2: 12 } },
    { tag: 'line', attrs: { x1: 4, y1: 18, x2: 20, y2: 18 } },
  ],
  plus: [
    { tag: 'line', attrs: { x1: 12, y1: 5, x2: 12, y2: 19 } },
    { tag: 'line', attrs: { x1: 5, y1: 12, x2: 19, y2: 12 } },
  ],
  terminal: [
    { tag: 'polyline', attrs: { points: '4 17 10 11 4 5' } },
    { tag: 'line', attrs: { x1: 12, y1: 19, x2: 20, y2: 19 } },
  ],
  inbox: [
    { tag: 'polyline', attrs: { points: '22 12 16 12 14 15 10 15 8 12 2 12' } },
    { tag: 'path', attrs: { d: 'M5.45 5.11L2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z' } },
  ],
  outbox: [
    { tag: 'path', attrs: { d: 'M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4' } },
    { tag: 'polyline', attrs: { points: '7 10 12 15 17 10' } },
    { tag: 'line', attrs: { x1: 12, y1: 15, x2: 12, y2: 3 } },
  ],
  paperclip: [
    { tag: 'path', attrs: { d: 'M21.44 11.05l-9.19 9.19a6 6 0 0 1-8.49-8.49l9.19-9.19a4 4 0 0 1 5.66 5.66l-9.2 9.19a2 2 0 0 1-2.83-2.83l8.49-8.48' } },
  ],
  send: [
    { tag: 'line', attrs: { x1: 22, y1: 2, x2: 11, y2: 13 } },
    { tag: 'polygon', attrs: { points: '22 2 15 22 11 13 2 9 22 2' } },
  ],
  mic: [
    { tag: 'path', attrs: { d: 'M12 1a3 3 0 0 0-3 3v8a3 3 0 0 0 6 0V4a3 3 0 0 0-3-3z' } },
    { tag: 'path', attrs: { d: 'M19 10v2a7 7 0 0 1-14 0v-2' } },
    { tag: 'line', attrs: { x1: 12, y1: 19, x2: 12, y2: 23 } },
    { tag: 'line', attrs: { x1: 8, y1: 23, x2: 16, y2: 23 } },
  ],
  settings: [
    { tag: 'circle', attrs: { cx: 12, cy: 12, r: 3 } },
    { tag: 'path', attrs: { d: 'M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1z' } },
  ],
  search: [
    { tag: 'circle', attrs: { cx: 11, cy: 11, r: 8 } },
    { tag: 'line', attrs: { x1: 21, y1: 21, x2: 16.65, y2: 16.65 } },
  ],
  trash: [
    { tag: 'polyline', attrs: { points: '3 6 5 6 21 6' } },
    { tag: 'path', attrs: { d: 'M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2' } },
  ],
  download: [
    { tag: 'path', attrs: { d: 'M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4' } },
    { tag: 'polyline', attrs: { points: '7 10 12 15 17 10' } },
    { tag: 'line', attrs: { x1: 12, y1: 15, x2: 12, y2: 3 } },
  ],
  refresh: [
    { tag: 'polyline', attrs: { points: '23 4 23 10 17 10' } },
    { tag: 'polyline', attrs: { points: '1 20 1 14 7 14' } },
    { tag: 'path', attrs: { d: 'M3.51 9a9 9 0 0 1 14.85-3.36L23 10M1 14l4.64 4.36A9 9 0 0 0 20.49 15' } },
  ],
  close: [
    { tag: 'line', attrs: { x1: 18, y1: 6, x2: 6, y2: 18 } },
    { tag: 'line', attrs: { x1: 6, y1: 6, x2: 18, y2: 18 } },
  ],
  shield: [
    { tag: 'path', attrs: { d: 'M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z' } },
  ],
  zap: [
    { tag: 'polygon', attrs: { points: '13 2 3 14 12 14 11 22 21 10 12 10 13 2' } },
  ],
  eye: [
    { tag: 'path', attrs: { d: 'M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z' } },
    { tag: 'circle', attrs: { cx: 12, cy: 12, r: 3 } },
  ],
  power: [
    { tag: 'path', attrs: { d: 'M18.36 6.64a9 9 0 1 1-12.73 0' } },
    { tag: 'line', attrs: { x1: 12, y1: 2, x2: 12, y2: 12 } },
  ],
  cpu: [
    { tag: 'rect', attrs: { x: 4, y: 4, width: 16, height: 16, rx: 2, ry: 2 } },
    { tag: 'rect', attrs: { x: 9, y: 9, width: 6, height: 6 } },
    { tag: 'line', attrs: { x1: 9, y1: 1, x2: 9, y2: 4 } },
    { tag: 'line', attrs: { x1: 15, y1: 1, x2: 15, y2: 4 } },
    { tag: 'line', attrs: { x1: 9, y1: 20, x2: 9, y2: 23 } },
    { tag: 'line', attrs: { x1: 15, y1: 20, x2: 15, y2: 23 } },
    { tag: 'line', attrs: { x1: 20, y1: 9, x2: 23, y2: 9 } },
    { tag: 'line', attrs: { x1: 20, y1: 14, x2: 23, y2: 14 } },
    { tag: 'line', attrs: { x1: 1, y1: 9, x2: 4, y2: 9 } },
    { tag: 'line', attrs: { x1: 1, y1: 14, x2: 4, y2: 14 } },
  ],
  cloud: [
    { tag: 'path', attrs: { d: 'M18 10h-1.26A8 8 0 1 0 9 20h9a5 5 0 0 0 0-10z' } },
  ],
  clipboard: [
    { tag: 'path', attrs: { d: 'M16 4h2a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h2' } },
    { tag: 'rect', attrs: { x: 8, y: 2, width: 8, height: 4, rx: 1, ry: 1 } },
  ],
  'chevron-up': [
    { tag: 'polyline', attrs: { points: '18 15 12 9 6 15' } },
  ],
  'chevron-down': [
    { tag: 'polyline', attrs: { points: '6 9 12 15 18 9' } },
  ],
  check: [
    { tag: 'polyline', attrs: { points: '20 6 9 17 4 12' } },
  ],
  alert: [
    { tag: 'circle', attrs: { cx: 12, cy: 12, r: 10 } },
    { tag: 'line', attrs: { x1: 12, y1: 8, x2: 12, y2: 12 } },
    { tag: 'line', attrs: { x1: 12, y1: 16, x2: 12.01, y2: 16 } },
  ],
  file: [
    { tag: 'path', attrs: { d: 'M13 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9z' } },
    { tag: 'polyline', attrs: { points: '13 2 13 9 20 9' } },
  ],
  clock: [
    { tag: 'circle', attrs: { cx: 12, cy: 12, r: 10 } },
    { tag: 'polyline', attrs: { points: '12 6 12 12 16 14' } },
  ],
  stop: [
    { tag: 'rect', attrs: { x: 6, y: 6, width: 12, height: 12, rx: 2, ry: 2 } },
  ],
  sun: [
    { tag: 'circle', attrs: { cx: 12, cy: 12, r: 4 } },
    { tag: 'line', attrs: { x1: 12, y1: 2, x2: 12, y2: 4 } },
    { tag: 'line', attrs: { x1: 12, y1: 20, x2: 12, y2: 22 } },
    { tag: 'line', attrs: { x1: 4.93, y1: 4.93, x2: 6.34, y2: 6.34 } },
    { tag: 'line', attrs: { x1: 17.66, y1: 17.66, x2: 19.07, y2: 19.07 } },
    { tag: 'line', attrs: { x1: 2, y1: 12, x2: 4, y2: 12 } },
    { tag: 'line', attrs: { x1: 20, y1: 12, x2: 22, y2: 12 } },
    { tag: 'line', attrs: { x1: 6.34, y1: 17.66, x2: 4.93, y2: 19.07 } },
    { tag: 'line', attrs: { x1: 19.07, y1: 4.93, x2: 17.66, y2: 6.34 } },
  ],
  moon: [
    { tag: 'path', attrs: { d: 'M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z' } },
  ],
  palette: [
    { tag: 'path', attrs: { d: 'M12 22a1 1 0 0 1 0-20 10 9 0 0 1 10 9 5 5 0 0 1-5 5h-2.25a1.75 1.75 0 0 0-1.4 2.8l.3.4a1.75 1.75 0 0 1-1.4 2.8z' } },
    { tag: 'circle', attrs: { cx: 13.5, cy: 6.5, r: 0.9 } },
    { tag: 'circle', attrs: { cx: 17.5, cy: 10.5, r: 0.9 } },
    { tag: 'circle', attrs: { cx: 8.5, cy: 7.5, r: 0.9 } },
    { tag: 'circle', attrs: { cx: 6.5, cy: 12.5, r: 0.9 } },
  ],
  sparkles: [
    { tag: 'path', attrs: { d: 'M12 3l1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9L12 3z' } },
    { tag: 'path', attrs: { d: 'M19 15l.9 2.1L22 18l-2.1.9L19 21l-.9-2.1L16 18l2.1-.9L19 15z' } },
  ],
  pin: [
    { tag: 'path', attrs: { d: 'M12 17v5' } },
    { tag: 'path', attrs: { d: 'M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z' } },
  ],
  edit: [
    { tag: 'path', attrs: { d: 'M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7' } },
    { tag: 'path', attrs: { d: 'M18.5 2.5a2.121 2.121 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z' } },
  ],
  share: [
    { tag: 'circle', attrs: { cx: 18, cy: 5, r: 3 } },
    { tag: 'circle', attrs: { cx: 6, cy: 12, r: 3 } },
    { tag: 'circle', attrs: { cx: 18, cy: 19, r: 3 } },
    { tag: 'line', attrs: { x1: 8.59, y1: 13.51, x2: 15.42, y2: 17.49 } },
    { tag: 'line', attrs: { x1: 15.41, y1: 6.51, x2: 8.59, y2: 10.49 } },
  ],
  columns: [
    { tag: 'rect', attrs: { x: 3, y: 3, width: 18, height: 18, rx: 2, ry: 2 } },
    { tag: 'line', attrs: { x1: 12, y1: 3, x2: 12, y2: 21 } },
  ],
  compare: [
    { tag: 'polyline', attrs: { points: '16 3 21 3 21 8' } },
    { tag: 'line', attrs: { x1: 4, y1: 20, x2: 21, y2: 3 } },
    { tag: 'polyline', attrs: { points: '21 16 21 21 16 21' } },
    { tag: 'line', attrs: { x1: 15, y1: 15, x2: 21, y2: 21 } },
    { tag: 'line', attrs: { x1: 4, y1: 4, x2: 9, y2: 9 } },
  ],
  tag: [
    { tag: 'path', attrs: { d: 'M20.59 13.41l-7.17 7.17a2 2 0 0 1-2.83 0L2 12V2h10l8.59 8.59a2 2 0 0 1 0 2.82z' } },
    { tag: 'line', attrs: { x1: 7, y1: 7, x2: 7.01, y2: 7 } },
  ],
  link: [
    { tag: 'path', attrs: { d: 'M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71' } },
    { tag: 'path', attrs: { d: 'M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71' } },
  ],
  bell: [
    { tag: 'path', attrs: { d: 'M18 8A6 6 0 0 0 6 8c0 7-3 9-3 9h18s-3-2-3-9' } },
    { tag: 'path', attrs: { d: 'M13.73 21a2 2 0 0 1-3.46 0' } },
  ],
  play: [
    { tag: 'polygon', attrs: { points: '5 3 19 12 5 21 5 3' } },
  ],
  lock: [
    { tag: 'rect', attrs: { x: 3, y: 11, width: 18, height: 11, rx: 2, ry: 2 } },
    { tag: 'path', attrs: { d: 'M7 11V7a5 5 0 0 1 10 0v4' } },
  ],
  'thumbs-up': [
    { tag: 'path', attrs: { d: 'M14 9V5a3 3 0 0 0-3-3l-4 9v11h11.28a2 2 0 0 0 2-1.7l1.38-9a2 2 0 0 0-2-2.3zM7 22H4a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2h3' } },
  ],
  'thumbs-down': [
    { tag: 'path', attrs: { d: 'M10 15v4a3 3 0 0 0 3 3l4-9V2H5.72a2 2 0 0 0-2 1.7l-1.38 9a2 2 0 0 0 2 2.3zm7-13h2.67A2.31 2.31 0 0 1 22 4v7a2.31 2.31 0 0 1-2.33 2H17' } },
  ],
  'trending-up': [
    { tag: 'polyline', attrs: { points: '23 6 13.5 15.5 8.5 10.5 1 18' } },
    { tag: 'polyline', attrs: { points: '17 6 23 6 23 12' } },
  ],
  'git-branch': [
    { tag: 'line', attrs: { x1: 6, y1: 3, x2: 6, y2: 15 } },
    { tag: 'circle', attrs: { cx: 18, cy: 6, r: 3 } },
    { tag: 'circle', attrs: { cx: 6, cy: 18, r: 3 } },
    { tag: 'path', attrs: { d: 'M18 9a9 9 0 0 1-9 9' } },
  ],
  minimize: [
    { tag: 'polyline', attrs: { points: '4 14 10 14 10 20' } },
    { tag: 'polyline', attrs: { points: '20 10 14 10 14 4' } },
    { tag: 'line', attrs: { x1: 14, y1: 10, x2: 21, y2: 3 } },
    { tag: 'line', attrs: { x1: 3, y1: 21, x2: 10, y2: 14 } },
  ],
  'folder-plus': [
    { tag: 'path', attrs: { d: 'M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z' } },
    { tag: 'line', attrs: { x1: 12, y1: 11, x2: 12, y2: 17 } },
    { tag: 'line', attrs: { x1: 9, y1: 14, x2: 15, y2: 14 } },
  ],
  gauge: [
    { tag: 'path', attrs: { d: 'M12 14l4-4' } },
    { tag: 'path', attrs: { d: 'M3.34 19a10 10 0 1 1 17.32 0' } },
  ],
  plug: [
    { tag: 'path', attrs: { d: 'M12 22v-5' } },
    { tag: 'path', attrs: { d: 'M9 8V2' } },
    { tag: 'path', attrs: { d: 'M15 8V2' } },
    { tag: 'path', attrs: { d: 'M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8Z' } },
  ],
  key: [
    { tag: 'circle', attrs: { cx: '7.5', cy: '15.5', r: '5.5' } },
    { tag: 'path', attrs: { d: 'm21 2-9.6 9.6' } },
    { tag: 'path', attrs: { d: 'm15.5 7.5 3 3L22 7l-3-3' } },
  ],
  'file-code': [
    { tag: 'path', attrs: { d: 'M14.5 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7.5L14.5 2z' } },
    { tag: 'polyline', attrs: { points: '14 2 14 8 20 8' } },
    { tag: 'path', attrs: { d: 'm10 13-2 2 2 2' } },
    { tag: 'path', attrs: { d: 'm14 17 2-2-2-2' } },
  ],
  copy: [
    { tag: 'rect', attrs: { width: '14', height: '14', x: '8', y: '8', rx: '2', ry: '2' } },
    { tag: 'path', attrs: { d: 'M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2' } },
  ],
  activity: [
    { tag: 'polyline', attrs: { points: '22 12 18 12 15 21 9 3 6 12 2 12' } },
  ],
  layers: [
    { tag: 'polygon', attrs: { points: '12 2 2 7 12 12 22 7 12 2' } },
    { tag: 'polyline', attrs: { points: '2 17 12 22 22 17' } },
    { tag: 'polyline', attrs: { points: '2 12 12 17 22 12' } },
  ],
  users: [
    { tag: 'path', attrs: { d: 'M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2' } },
    { tag: 'circle', attrs: { cx: 9, cy: 7, r: 4 } },
    { tag: 'path', attrs: { d: 'M22 21v-2a4 4 0 0 0-3-3.87' } },
    { tag: 'path', attrs: { d: 'M16 3.13a4 4 0 0 1 0 7.75' } },
  ],
  'message-circle': [
    { tag: 'path', attrs: { d: 'M21 11.5a8.38 8.38 0 0 1-.9 3.8 8.5 8.5 0 0 1-7.6 4.7 8.38 8.38 0 0 1-3.8-.9L3 21l1.9-5.7a8.38 8.38 0 0 1-.9-3.8 8.5 8.5 0 0 1 4.7-7.6 8.38 8.38 0 0 1 3.8-.9h.5a8.48 8.48 0 0 1 8 8v.5z' } },
  ],
};

export function resolveIconShapes(name: IconName): IconShape[] {
  return ICONS[name] ?? [];
}
