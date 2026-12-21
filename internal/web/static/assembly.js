// Each cartridge represents an available role of the selected product.
// Geometry remains aligned while selecting a different role.
const repeat = (length, draw) => Array.from({ length }, (_, i) => draw(i)).join('')
const lid = `
<path d="M26 0 207 -84 387 -5 389 1 210 89 26 8Z" fill="#212323"/>
<path d="m26 0 176-85h10l177 80v7L213 85h-9L26 6Z" fill="url(#cover)" stroke="#555853"/>
<path d="m26 0 178 81h9L389-4M46-10 207 63 369-13" stroke="#fff" opacity=".45" fill="none"/>
<path d="m55-6 149 68h10l146-70-150-68h-7z" fill="#282b2a" stroke="#111"/>
<path d="m55-7 149 68h10l146-70-150-68h-7z" fill="url(#brushed)" stroke="#696c66" />
<g transform="matrix(1 .45 -1 .477 207 -73)">
  <path d="M0 82V0h143v139H0V98" stroke="#7d8077" stroke-width=".7" fill="none"/>
  <g fill="#141615" stroke="#636663" stroke-width=".6">
    ${repeat(17, (i) => `<rect x="${13 + i * 7.2}" y="10" width="3" height="24" rx="1"/>`)}
    ${repeat(17, (i) => `<rect x="${13 + i * 7.2}" y="105" width="3" height="24" rx="1"/>`)}
  </g>
  <g class="engraved">
    <path d="M11 54h31l6 6v9l-7 7 9 13H37L26 72l5-5h6v-4H11zm0 13h10v22H11zM60 54h30v9H64l-2 3v11l2 2h26l-4 10H60l-9-9V63zm34 0h10v23l3 2h8l2-2V54h11v27l-8 8h-18l-8-8z"/>
  </g>
</g>
<g fill="#101110" stroke="#71746d">${[
  [43, 0],
  [207, -79],
  [371, -4],
  [209, 77],
]
  .map(([x, y]) => `<ellipse cx="${x}" cy="${y}" rx="4" ry="2"/>`)
  .join('')}</g>
`

function layer(y, selected, running, top) {
  const front = selected ? 'url(#hi)' : 'url(#front)'
  const side = selected ? '#c7c800' : '#181a19'
  const edge = selected ? '#ffffa2' : '#676a67'
  const inset = selected ? '#b8b900' : '#3e403f'
  const depth = selected ? 10 : 0
  return `<g transform="translate(${-depth * 1.5} ${y + depth * 0.75})">
    <path d="m32 9 175-82 177 79v28l-170 84h-12L32 40Z" fill="#0d0e0d"/>
    <path d="m26 0 178-85h8L389-5v8L212 88h-8L26 7Z" fill="url(#cover)" stroke="#0d0e0d"/>
    <path d="m27 0 177 80h9L389-5" stroke="#909389" fill="none"/>
    <path d="M29 3 204 83l8 1 174-83v26l-175 86-8-1L29 32Z" fill="#111211" stroke="#0d0e0d"/>
    <path d="m27 3 177 80v28L27 31Z" fill="${front}" stroke="#080a09" stroke-width="1"/>
    <path d="m27 4 177 80" fill="none" stroke="${edge}"/>
    <path d="M204 83h9l175-84v27l-175 85-9 1z" fill="${side}" stroke="#101110"/>
    <path d="M214 85 388 0" stroke="${edge}"/>
    <g transform="matrix(1 .45 0 1 28 3)">
      <rect x="7" y="6" width="20" height="16" rx="2" fill="${inset}"/>
      <rect x="10" y="9" width="14" height="9" fill="#131514" stroke="#5a5d58"/>
      <rect x="12" y="11" width="10" height="4" fill="${running ? '#50f3ad' : '#383b37'}"/>
      <rect x="33" y="6" width="46" height="17" rx="2" fill="none" stroke="${inset}"/>
      <path d="M37 11h37v7H37z" fill="#171915"/>
      ${repeat(11, (i) => `<path d="M${40 + i * 3} 14v3" stroke="#a9aa83"/>`)}
      <g fill="#111211" stroke="${inset}" stroke-width=".6">${repeat(14, (i) => `<rect x="${89 + i * 5.6}" y="6" width="3.1" height="17" rx=".9"/>`)}</g>
      <circle cx="171" cy="14" r="2" fill="#111"/>
    </g>
    <g transform="matrix(1 -.48 0 1 214 83)" fill="#101110">
      <rect x="9" y="6" width="75" height="16" rx="1"/>
      ${repeat(18, (i) => `<path d="M${12 + i * 4} 8v12" stroke="#353634" stroke-width="2"/>`)}
      <path d="M95 6h61v15H95z" fill="${inset}" stroke="#181a18"/>
      <path d="M101 11h49v6h-49z" />
      <circle cx="167" cy="14" r="2"/>
    </g>
    ${top ? lid : ''}
  </g>`
}

export function assembly(items, selected, instances) {
  const count = Math.min(4, items.length)
  const step = count > 3 ? 31 : 37
  const lower = 167
  return `<svg viewBox="0 0 420 315" class="machine" aria-hidden="true">
    <defs>
     <linearGradient id="front" x2=".95" y2=".2"><stop stop-color="#434642"/><stop offset="1" stop-color="#292b29"/></linearGradient>
     <linearGradient id="cover" x1=".3" x2=".75" y2="1"><stop stop-color="#757871"/><stop offset=".4" stop-color="#40423f"/><stop offset="1" stop-color="#292c28"/></linearGradient>
     <linearGradient id="brushed" x1="0" y1=".65" x2="1" y2=".33"><stop stop-color="#484b47"/><stop offset=".34" stop-color="#343733"/><stop offset="1" stop-color="#252724"/></linearGradient>
     <linearGradient id="hi" x1="0" y1="0" x2="1" y2=".4"><stop stop-color="#ffff4b"/><stop offset="1" stop-color="#fffa00"/></linearGradient>
     <radialGradient id="shade"><stop stop-color="#090c0b" stop-opacity=".72"/><stop offset="1" stop-opacity="0" stop-color="#131412"/></radialGradient>
    </defs>
    <ellipse cx="215" cy="216" rx="206" ry="98" fill="url(#shade)"/>
    <path d="m33 174 176-80 177 78v15L213 274h-10L33 193Z" fill="#151715"/>
    <path d="m33 174 176-80 177 78-174 87h-8Z" fill="#454743"/>
    <path d="m33 175 170 86h10l173-88" stroke="#757873" fill="none"/>
    ${repeat(count, (k) => {
      const idx = count - 1 - k,
        role = items[idx]
      return layer(
        lower - 17 - k * step,
        role.id === selected,
        instances.some((i) => i.module === role.id && i.state === 'running'),
        idx === 0,
      )
    })}
  </svg>`
}
