import garageLogo from "@/assets/garage-logo.svg";
import { CSSProperties } from "react";

// Hub and zone centers in the 400×400 viewBox; the zone cards are placed at
// the same points as percentages, so lines and cards meet at any size.
const HUB = { x: 200, y: 200 };
const ZONES = [
  { name: "zone a", x: 200, y: 62 },
  { name: "zone b", x: 80, y: 269 },
  { name: "zone c", x: 320, y: 269 },
];

/**
 * Garage writing one object to three zones: a pulse leaves the hub for each
 * zone once after load and a slot in that zone fills as it lands. Pointing at
 * the panel replays it. Purely decorative (the panel is aria-hidden), and the
 * resting state already shows the three copies, which is all reduced motion
 * shows.
 */
export default function ReplicationDiagram() {
  return (
    <div className="rf-repl">
      <svg viewBox="0 0 400 400" className="absolute inset-0 h-full w-full">
        <circle cx={HUB.x} cy={HUB.y} r="138" className="rf-repl-orbit" />
        {ZONES.map((z, i) => (
          <g key={z.name} style={{ "--i": i } as CSSProperties}>
            <line x1={HUB.x} y1={HUB.y} x2={z.x} y2={z.y} className="rf-repl-line" />
            <line
              x1={HUB.x}
              y1={HUB.y}
              x2={z.x}
              y2={z.y}
              pathLength={100}
              className="rf-repl-pulse"
            />
          </g>
        ))}
      </svg>

      <div className="rf-repl-hub" style={{ left: "50%", top: "50%" }}>
        <img src={garageLogo} alt="" />
      </div>

      {ZONES.map((z, i) => (
        <div
          key={z.name}
          className="rf-repl-zone"
          style={
            {
              left: `${(z.x / 400) * 100}%`,
              top: `${(z.y / 400) * 100}%`,
              "--i": i,
            } as CSSProperties
          }
        >
          <span className="rf-repl-zone-name">{z.name}</span>
          <span className="rf-repl-slots">
            <i />
            <i className="rf-repl-copy" />
            <i />
          </span>
        </div>
      ))}
    </div>
  );
}
