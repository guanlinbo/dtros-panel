import { Laptop, ShieldCheck, Smartphone } from 'lucide-react'

// 经纬度只用于示意图轮廓，不对应节点位置，也不用于归属判断。
type Point = [number, number]
const shapes: Point[][] = [
  [
    [-14, 36],
    [-22, 53],
    [-6, 58],
    [6, 57],
    [4, 62],
    [20, 70],
    [29, 70],
    [32, 65],
    [38, 66],
    [44, 68],
    [48, 66],
    [58, 68],
    [66, 73],
    [70, 70],
    [71, 66],
    [76, 73],
    [82, 72],
    [87, 74],
    [102, 78],
    [114, 74],
    [110, 72],
    [127, 73],
    [139, 71],
    [152, 73],
    [166, 70],
    [179, 71],
    [179, 62],
    [165, 57],
    [160, 58],
    [160, 55],
    [156, 50],
    [155, 56],
    [159, 61],
    [148, 60],
    [142, 58],
    [140, 54],
    [137, 54],
    [143, 48],
    [139, 45],
    [135, 43],
    [131, 42],
    [128, 39],
    [129, 35],
    [126, 34],
    [126, 38],
    [122, 40],
    [119, 39],
    [121, 37],
    [118, 35],
    [121, 33],
    [120, 31],
    [122, 30],
    [120, 26],
    [117, 23],
    [112, 22],
    [108, 21],
    [106, 18],
    [109, 13],
    [108, 10],
    [104, 9],
    [105, 12],
    [101, 13],
    [100, 9],
    [104, 2],
    [101, 3],
    [98, 9],
    [98, 16],
    [95, 16],
    [91, 22],
    [88, 21],
    [87, 19],
    [81, 16],
    [80, 10],
    [77, 8],
    [73, 15],
    [73, 20],
    [70, 21],
    [68, 24],
    [60, 25],
    [57, 27],
    [55, 26],
    [52, 27],
    [48, 30],
    [51, 25],
    [56, 26],
    [59, 23],
    [57, 19],
    [51, 16],
    [47, 14],
    [44, 13],
    [40, 21],
    [35, 28],
    [34, 31],
    [28, 36],
    [23, 39],
    [15, 37],
    [13, 43],
    [7, 43],
    [3, 40],
  ],
  [
    [-16, 30],
    [-5, 36],
    [9, 37],
    [13, 33],
    [20, 31],
    [23, 33],
    [30, 31],
    [33, 31],
    [36, 26],
    [40, 18],
    [43, 12],
    [52, 12],
    [48, 5],
    [42, 1],
    [40, -6],
    [41, -12],
    [39, -16],
    [35, -20],
    [35, -25],
    [32, -29],
    [27, -34],
    [18, -34],
    [14, -23],
    [11, -17],
    [13, -12],
    [9, -4],
    [9, 4],
    [3, 6],
    [-7, 4],
    [-14, 9],
    [-17, 16],
  ],
  [
    [112, -22],
    [116, -20],
    [121, -18],
    [124, -14],
    [129, -15],
    [131, -11],
    [137, -12],
    [136, -15],
    [141, -17],
    [143, -11],
    [146, -19],
    [152, -25],
    [153, -30],
    [150, -36],
    [146, -39],
    [140, -38],
    [134, -34],
    [129, -32],
    [123, -34],
    [117, -35],
    [115, -30],
  ],
  [
    [130, -1],
    [134, -2],
    [135, -4],
    [139, -2],
    [144, -4],
    [151, -10],
    [146, -9],
    [142, -6],
    [139, -9],
    [136, -6],
  ],
  [
    [95, 6],
    [101, 2],
    [106, -4],
    [104, -6],
    [98, 0],
  ],
  [
    [105, -6],
    [112, -6],
    [115, -8],
    [107, -8],
  ],
  [
    [109, 1],
    [114, 3],
    [117, 7],
    [119, 5],
    [118, 1],
    [116, -4],
    [111, -3],
  ],
  [
    [119, -4],
    [121, 1],
    [125, 2],
    [122, -1],
    [124, -4],
  ],
  [
    [120, 18],
    [122, 18],
    [123, 14],
    [126, 9],
    [125, 5],
    [122, 7],
    [123, 12],
    [120, 15],
  ],
  [
    [120, 22],
    [122, 24],
    [122, 26],
    [120, 25],
  ],
  [
    [108, 20],
    [111, 20],
    [110, 18],
    [108, 18],
  ],
  [
    [130, 31],
    [132, 34],
    [136, 35],
    [140, 40],
    [141, 40],
    [141, 36],
    [139, 35],
    [135, 34],
    [131, 31],
  ],
  [
    [139, 43],
    [141, 46],
    [145, 44],
    [144, 42],
    [142, 43],
    [140, 41],
  ],
  [
    [142, 46],
    [144, 47],
    [143, 54],
    [141, 53],
  ],
  [
    [43, -24],
    [44, -17],
    [47, -15],
    [50, -12],
    [49, -19],
    [46, -25],
  ],
  [
    [80, 10],
    [82, 8],
    [81, 6],
    [80, 6],
  ],
]
function land(x: number, y: number, polygon: Point[]) {
  let inside = false
  for (let i = 0, j = polygon.length - 1; i < polygon.length; j = i++) {
    const [a, b] = polygon[i],
      [c, d] = polygon[j]
    if (b > y !== d > y && x < ((c - a) * (y - b)) / (d - b) + a) inside = !inside
  }
  return inside
}

const rad = Math.PI / 180
const lat = 23 * rad
const lon = 91
const radius = 200
function wire() {
  let lines = ''
  for (const isLatitude of [true, false]) {
    for (let a = isLatitude ? -75 : -180; a <= (isLatitude ? 75 : 165); a += 15) {
      let visible = false
      for (let b = isLatitude ? -180 : -90; b <= (isLatitude ? 180 : 90); b += 3) {
        const theta = rad * (isLatitude ? a : b),
          phi = rad * (isLatitude ? b : a)
        const x = Math.cos(theta) * Math.sin(phi),
          z = Math.cos(theta) * Math.cos(phi)
        if (Math.sin(lat) * Math.sin(theta) + Math.cos(lat) * z < 0) {
          visible = false
          continue
        }
        const y = Math.sin(lat) * z - Math.cos(lat) * Math.sin(theta)
        lines += (visible ? 'L' : 'M') + (radius * x).toFixed(1) + ' ' + (radius * y).toFixed(1)
        visible = true
      }
    }
  }
  return lines
}
function coast() {
  let path = ''
  for (let y = -198; y <= 198; y += 5) {
    for (let x = -198; x <= 198; x += 5) {
      const z = Math.sqrt(radius * radius - x * x - y * y)
      if (!Number.isFinite(z)) continue
      const phi = Math.asin((-y * Math.cos(lat) + z * Math.sin(lat)) / radius) / rad
      const theta = lon + Math.atan2(x, z * Math.cos(lat) + y * Math.sin(lat)) / rad
      if (shapes.some((p) => land(theta, phi, p))) path += 'M' + x + ' ' + y + 'h.1'
    }
  }
  return path
}
const lines = wire()
const dots = coast()
const edges = [
  'M153 182 Q293 -5 463 185',
  'M153 182 Q390 145 396 414',
  'M396 414 Q672 204 463 185',
  'M206 356 Q263 114 463 185',
  'M206 356 Q90 200 275 114',
  'M396 414 Q265 467 206 356',
]
export default function Globe() {
  return (
    <div className="st-globe" aria-hidden="true">
      <svg viewBox="0 0 660 534" fill="none">
        <defs>
          <radialGradient id="st-ocean" cx=".26" cy=".22" r=".82">
            <stop stopColor="#fbfffe" />
            <stop offset=".5" stopColor="#c1f9ef" />
            <stop offset=".75" stopColor="#8ddfd9" />
            <stop offset=".95" stopColor="#349daa" />
            <stop offset="1" stopColor="#1c7f9d" />
          </radialGradient>
          <radialGradient id="st-rim" cx=".5" cy=".5" r=".5">
            <stop offset=".86" stopColor="white" stopOpacity="0" />
            <stop offset=".97" stopColor="#affef5" stopOpacity=".23" />
            <stop offset="1" stopColor="white" stopOpacity=".92" />
          </radialGradient>
          <linearGradient id="st-continent" x1="0" y1=".2" x2=".8" y2="1">
            <stop stopColor="#4cd4b4" />
            <stop offset=".46" stopColor="#049f94" />
            <stop offset=".86" stopColor="#087583" />
            <stop offset="1" stopColor="#00677a" />
          </linearGradient>
          <linearGradient id="st-link" x2="1" y2="0">
            <stop stopColor="#018f89" />
            <stop offset=".65" stopColor="#007990" />
            <stop offset="1" stopColor="#0e9b82" />
          </linearGradient>
          <linearGradient id="st-ring" x1=".02" y1=".1" x2=".9" y2=".9">
            <stop stopColor="#2fb6bf" />
            <stop offset=".5" stopColor="#c5fffd" />
            <stop offset="1" stopColor="#00967d" />
          </linearGradient>
          <radialGradient id="st-light">
            <stop stopColor="#fff" />
            <stop offset=".25" stopColor="#ccffed" stopOpacity=".65" />
            <stop offset="1" stopColor="#b4ffef" stopOpacity="0" />
          </radialGradient>
        </defs>
        <g transform="translate(330 263)">
          <g stroke="currentColor">
            <circle r="246" opacity=".26" strokeDasharray="1 7" strokeWidth="5" />
            <circle r="232" opacity=".22" />
            <ellipse rx="310" ry="100" transform="rotate(-20)" opacity=".45" />
            <ellipse rx="271" ry="127" transform="rotate(33)" strokeDasharray="4 5" opacity=".35" />
          </g>
          <g transform="rotate(-12)">
            <circle r="204" stroke="#a1f4e6" strokeOpacity=".52" strokeWidth="6" />
            <circle r="200" fill="url(#st-ocean)" />
            <path d={lines} stroke="#239da4" strokeWidth=".65" opacity=".32" />
            <path d={dots} stroke="url(#st-continent)" strokeWidth="3.15" strokeLinecap="round" />
            <circle r="200" fill="url(#st-rim)" />
          </g>
          <g transform="rotate(-20)">
            <path d="M-310 0 A310 100 0 0 0 310 0" stroke="url(#st-ring)" strokeWidth="2" />
            <circle cx="-272" cy="48" r="5" fill="#1cab9b" />
            <circle cx="202" cy="76" r="4" fill="#f9ffff" />
          </g>
        </g>
        {edges.map((edge) => (
          <g key={edge}>
            <path d={edge} stroke="#e5ffff" strokeWidth="3.6" opacity=".74" />
            <path d={edge} stroke="url(#st-link)" strokeWidth="1.6" />
          </g>
        ))}
        {[
          [153, 182],
          [463, 185],
          [396, 414],
          [206, 356],
          [275, 114],
        ].map(([x, y]) => (
          <g key={x} transform={`translate(${x} ${y})`}>
            <circle r="30" fill="url(#st-light)" />
            <circle r="11" stroke="#07b89f" strokeWidth="1.5" />
            <circle r="6" stroke="white" strokeWidth="2" fill="#00af90" />
          </g>
        ))}
        <g fill="#19a898">
          <circle cx="120" cy="386" r="4" />
          <circle cx="534" cy="126" r="5" />
          <circle cx="575" cy="298" r="3" />
        </g>
      </svg>
      <div className="st-float st-float-a">
        <Laptop />
      </div>
      <div className="st-float st-float-b">
        <ShieldCheck />
      </div>
      <div className="st-float st-float-c">
        <Smartphone />
      </div>
    </div>
  )
}
