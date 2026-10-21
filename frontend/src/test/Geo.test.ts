import { describe, it, expect } from "vitest";
import {
  CLUSTER_RADIUS,
  clusterLabel,
  clusterPoints,
  countryTallies,
  formatCoord,
  geoPoints,
  placeLabel,
  project,
} from "../lib/geo";
import { WORLD_H, WORLD_LAND_PATH, WORLD_W } from "../lib/worldLand";
import type { ResultRow } from "../lib/wails";

function row(partial: Partial<ResultRow> & { extra?: string }): ResultRow {
  return { seq: 1, target: "example.com", state: "located", ...partial };
}

const LONDON = JSON.stringify({
  latitude: 51.5072,
  longitude: -0.1276,
  city: "London",
  country: "United Kingdom",
  country_code: "GB",
  org: "Example Ltd",
});

describe("project", () => {
  it("maps the corners of the world onto the viewBox", () => {
    expect(project(-180, 90)).toEqual({ x: 0, y: 0 });
    expect(project(180, -90)).toEqual({ x: WORLD_W, y: WORLD_H });
  });

  it("puts null island at the centre", () => {
    expect(project(0, 0)).toEqual({ x: WORLD_W / 2, y: WORLD_H / 2 });
  });
});

describe("geoPoints", () => {
  it("reads coordinates out of the extra column", () => {
    const points = geoPoints([row({ target: "a.example", extra: LONDON })]);
    expect(points).toHaveLength(1);
    expect(points[0]).toMatchObject({
      lat: 51.5072,
      lon: -0.1276,
      target: "a.example",
      targets: ["a.example"],
      count: 1,
      city: "London",
      country: "United Kingdom",
    });
  });

  it("places the point where the land path expects it", () => {
    const [p] = geoPoints([row({ extra: LONDON })]);
    const expected = project(-0.1276, 51.5072);
    expect(p.x).toBeCloseTo(expected.x, 6);
    expect(p.y).toBeCloseTo(expected.y, 6);
    // London di peta 720x360: sedikit kiri dari tengah, seperempat dari atas.
    expect(p.x).toBeGreaterThan(355);
    expect(p.x).toBeLessThan(365);
    expect(p.y).toBeGreaterThan(70);
    expect(p.y).toBeLessThan(80);
  });

  it("skips rows without coordinates instead of drawing them at 0,0", () => {
    const points = geoPoints([
      row({ target: "private", extra: JSON.stringify({ state: "private", detail: "RFC1918" }) }),
      row({ target: "broken", extra: "{not json" }),
      row({ target: "empty" }),
      row({ target: "good", extra: LONDON }),
    ]);
    expect(points.map((p) => p.target)).toEqual(["good"]);
  });

  it("rejects out-of-range and non-numeric coordinates", () => {
    const points = geoPoints([
      row({ target: "lat-too-big", extra: JSON.stringify({ latitude: 91, longitude: 0 }) }),
      row({ target: "lon-too-big", extra: JSON.stringify({ latitude: 0, longitude: 181 }) }),
      row({ target: "nan", extra: JSON.stringify({ latitude: "north", longitude: 0 }) }),
      row({ target: "null", extra: JSON.stringify({ latitude: null, longitude: null }) }),
    ]);
    expect(points).toEqual([]);
  });

  it("accepts numeric strings, which some payloads carry", () => {
    const [p] = geoPoints([
      row({ extra: JSON.stringify({ latitude: "-33.8688", longitude: "151.2093" }) }),
    ]);
    expect(p.lat).toBeCloseTo(-33.8688, 4);
    expect(p.lon).toBeCloseTo(151.2093, 4);
  });

  it("merges hosts that share a city into one point", () => {
    const points = geoPoints([
      row({ seq: 1, target: "a.example", extra: LONDON }),
      row({ seq: 2, target: "b.example", extra: LONDON }),
      row({ seq: 3, target: "a.example", extra: LONDON }),
      row({
        seq: 4,
        target: "c.example",
        extra: JSON.stringify({ latitude: 35.6762, longitude: 139.6503, city: "Tokyo" }),
      }),
    ]);
    expect(points).toHaveLength(2);
    const london = points.find((p) => p.city === "London")!;
    // Tiga baris, dua host: satu host yang muncul dua kali tetap satu.
    expect(london.count).toBe(2);
    expect(london.targets).toEqual(["a.example", "b.example"]);
  });

  it("keeps points a hair apart separate", () => {
    const points = geoPoints([
      row({ target: "a", extra: JSON.stringify({ latitude: 51.5, longitude: -0.12 }) }),
      row({ target: "b", extra: JSON.stringify({ latitude: 51.5, longitude: -0.11 }) }),
    ]);
    expect(points).toHaveLength(2);
  });
});

describe("countryTallies", () => {
  it("counts points per country, most first", () => {
    const points = geoPoints([
      row({ seq: 1, target: "a", extra: LONDON }),
      row({ seq: 2, target: "b", extra: LONDON }),
      row({
        seq: 3,
        target: "c",
        extra: JSON.stringify({ latitude: 35.6, longitude: 139.6, country: "Japan" }),
      }),
    ]);
    expect(countryTallies(points)).toEqual([
      { country: "United Kingdom", count: 2 },
      { country: "Japan", count: 1 },
    ]);
  });

  it("falls back to the country code, then Unknown", () => {
    const points = geoPoints([
      row({ seq: 1, target: "a", extra: JSON.stringify({ latitude: 1, longitude: 1, country_code: "SG" }) }),
      row({ seq: 2, target: "b", extra: JSON.stringify({ latitude: 2, longitude: 2 }) }),
    ]);
    expect(countryTallies(points)).toEqual([
      { country: "SG", count: 1 },
      { country: "Unknown", count: 1 },
    ]);
  });

  it("caps the list", () => {
    const rows = Array.from({ length: 9 }, (_, i) =>
      row({
        seq: i,
        target: `h${i}`,
        extra: JSON.stringify({ latitude: i, longitude: i, country: `C${i}` }),
      }),
    );
    expect(countryTallies(geoPoints(rows), 3)).toHaveLength(3);
  });
});

describe("labels", () => {
  it("joins city and country, skipping what is missing", () => {
    const [full] = geoPoints([row({ extra: LONDON })]);
    expect(placeLabel(full)).toBe("London, United Kingdom");

    const [cityOnly] = geoPoints([
      row({ extra: JSON.stringify({ latitude: 1, longitude: 1, city: "Lagos" }) }),
    ]);
    expect(placeLabel(cityOnly)).toBe("Lagos");
  });

  it("formats coordinates with a hemisphere", () => {
    expect(formatCoord(51.5072, -0.1276)).toBe("51.51°N 0.13°W");
    expect(formatCoord(-33.8688, 151.2093)).toBe("33.87°S 151.21°E");
  });
});

describe("clusterPoints", () => {
  // San Francisco dan Mountain View berjarak ~0.3 derajat: di peta 720 px
  // itu di bawah satu piksel, jadi keduanya harus jadi satu penanda.
  const SF = { latitude: 37.7749, longitude: -122.4194, city: "San Francisco", country: "United States" };
  const MV = { latitude: 37.386, longitude: -122.0838, city: "Mountain View", country: "United States" };

  it("merges markers that would overlap on screen", () => {
    const points = geoPoints([
      row({ seq: 1, target: "a", extra: JSON.stringify(SF) }),
      row({ seq: 2, target: "b", extra: JSON.stringify(MV) }),
    ]);
    expect(points).toHaveLength(2);

    const clusters = clusterPoints(points);
    expect(clusters).toHaveLength(1);
    expect(clusters[0].count).toBe(2);
    expect(clusters[0].targets).toEqual(["a", "b"]);
    expect(clusters[0].places).toEqual(["San Francisco, United States", "Mountain View, United States"]);
  });

  it("anchors a cluster on a real host location, not an average", () => {
    const points = geoPoints([
      row({ seq: 1, target: "a", extra: JSON.stringify(SF) }),
      row({ seq: 2, target: "b", extra: JSON.stringify(MV) }),
    ]);
    const [cluster] = clusterPoints(points);
    const anchor = points.find((p) => p.x === cluster.x && p.y === cluster.y);
    expect(anchor).toBeDefined();
    expect([SF.latitude, MV.latitude]).toContain(anchor!.lat);
  });

  it("keeps distant markers separate", () => {
    const points = geoPoints([
      row({ seq: 1, target: "a", extra: LONDON }),
      row({
        seq: 2,
        target: "b",
        extra: JSON.stringify({ latitude: 35.6762, longitude: 139.6503, city: "Tokyo" }),
      }),
    ]);
    expect(clusterPoints(points)).toHaveLength(2);
  });

  it("respects the radius boundary", () => {
    // 12 satuan viewBox = 6 derajat bujur; di atas radius 10.
    const near = { latitude: 0, longitude: 0, city: "A" };
    const inside = { latitude: 0, longitude: 3, city: "B" }; // 6 satuan
    const outside = { latitude: 0, longitude: 7, city: "C" }; // 14 satuan
    const points = geoPoints([
      row({ seq: 1, target: "a", extra: JSON.stringify(near) }),
      row({ seq: 2, target: "b", extra: JSON.stringify(inside) }),
      row({ seq: 3, target: "c", extra: JSON.stringify(outside) }),
    ]);
    const clusters = clusterPoints(points);
    expect(clusters).toHaveLength(2);
    const merged = clusters.find((c) => c.count === 2)!;
    expect(merged.places).toEqual(["A", "B"]);
    expect(CLUSTER_RADIUS).toBe(10);
  });

  it("counts hosts, not rows, when a city repeats", () => {
    const points = geoPoints([
      row({ seq: 1, target: "a", extra: LONDON }),
      row({ seq: 2, target: "a", extra: LONDON }),
      row({ seq: 3, target: "b", extra: LONDON }),
    ]);
    const [cluster] = clusterPoints(points);
    expect(cluster.count).toBe(2);
    expect(cluster.targets).toEqual(["a", "b"]);
    expect(cluster.places).toEqual(["London, United Kingdom"]);
  });

  it("labels one place plainly and several places with a remainder", () => {
    const single = clusterPoints(geoPoints([row({ target: "a", extra: LONDON })]));
    expect(clusterLabel(single[0])).toBe("London, United Kingdom");

    const multi = clusterPoints(
      geoPoints([
        row({ seq: 1, target: "a", extra: JSON.stringify(SF) }),
        row({ seq: 2, target: "b", extra: JSON.stringify(MV) }),
      ]),
    );
    expect(clusterLabel(multi[0])).toBe("San Francisco, United States +1 more");
  });

  it("returns no label for markers with no place name", () => {
    const clusters = clusterPoints(
      geoPoints([row({ target: "a", extra: JSON.stringify({ latitude: 1, longitude: 1 }) })]),
    );
    expect(clusterLabel(clusters[0])).toBe("");
  });
});

describe("world land path", () => {
  it("is a closed path made of many rings", () => {
    expect(WORLD_LAND_PATH.startsWith("M")).toBe(true);
    expect(WORLD_LAND_PATH.endsWith("Z")).toBe(true);
    expect(WORLD_LAND_PATH.split("Z").filter(Boolean).length).toBeGreaterThan(100);
  });

  it("stays inside the viewBox", () => {
    const nums = [...WORLD_LAND_PATH.matchAll(/([ML])(-?\d+) (-?\d+)/g)];
    expect(nums.length).toBeGreaterThan(1000);
    for (const [, , x, y] of nums) {
      expect(Number(x)).toBeGreaterThanOrEqual(0);
      expect(Number(x)).toBeLessThanOrEqual(WORLD_W);
      expect(Number(y)).toBeGreaterThanOrEqual(0);
      expect(Number(y)).toBeLessThanOrEqual(WORLD_H);
    }
  });

  it("contains the reference cities and not the reference oceans", () => {
    // Titik uji yang sama dipakai saat menyederhanakan garis pantai:
    // kalau toleransi berubah terlalu jauh, kota pesisir mulai jatuh ke
    // laut dan test ini menangkapnya.
    const rings = parseRings(WORLD_LAND_PATH);
    const isLand = (lon: number, lat: number) => {
      const { x, y } = project(lon, lat);
      return rings.some((r) => inRing(r, x, y));
    };

    const land: Array<[string, number, number]> = [
      ["London", -0.1, 51.5],
      ["New York", -74, 40.7],
      ["Tokyo", 139.7, 35.7],
      ["Cape Town", 18.4, -33.9],
      ["Buenos Aires", -58.4, -34.6],
      ["Sydney", 151.2, -33.9],
      ["Moscow", 37.6, 55.8],
      ["Cairo", 31.2, 30],
      ["Delhi", 77.2, 28.6],
      ["Brasilia", -47.9, -15.8],
      ["Nairobi", 36.8, -1.3],
      ["Reykjavik", -21.9, 64.1],
      ["Anchorage", -149.9, 61.2],
      ["Singapore", 103.8, 1.35],
      ["Beijing", 116.4, 39.9],
      ["Tehran", 51.4, 35.7],
      ["Jakarta", 106.8, -6.2],
      ["Lima", -77.0, -12.0],
      ["Mexico City", -99.1, 19.4],
      ["Helsinki", 24.9, 60.2],
      ["Perth", 115.9, -31.9],
      ["Auckland", 174.76, -36.85],
      ["Dubai", 55.3, 25.2],
      ["Bangkok", 100.5, 13.75],
    ];
    const ocean: Array<[string, number, number]> = [
      ["Gulf of Guinea", 0, 0],
      ["Mid Pacific", -140, 0],
      ["Mid Atlantic", -30, 40],
      ["Southern Ocean", 0, -60],
      ["Indian Ocean", 80, -30],
      ["North Pacific", -170, 45],
      ["Arabian Sea", 62, 15],
      ["Coral Sea", 155, -20],
      ["Tasman", 160, -40],
      ["Bering", -175, 55],
      ["South Atlantic", -15, -35],
      ["Bay of Bengal", 88, 15],
      ["Caribbean", -75, 15],
    ];

    expect(land.filter(([, lon, lat]) => !isLand(lon, lat)).map(([n]) => n)).toEqual([]);
    expect(ocean.filter(([, lon, lat]) => isLand(lon, lat)).map(([n]) => n)).toEqual([]);
  });
});

function parseRings(d: string): number[][][] {
  const rings: number[][][] = [];
  let cur: number[][] | null = null;
  for (const m of d.matchAll(/([ML])(-?\d+) (-?\d+)/g)) {
    if (m[1] === "M") {
      cur = [];
      rings.push(cur);
    }
    cur!.push([Number(m[2]), Number(m[3])]);
  }
  return rings;
}

function inRing(ring: number[][], x: number, y: number): boolean {
  let inside = false;
  for (let i = 0, j = ring.length - 1; i < ring.length; j = i++) {
    const [xi, yi] = ring[i];
    const [xj, yj] = ring[j];
    if (yi > y !== yj > y && x < ((xj - xi) * (y - yi)) / (yj - yi) + xi) inside = !inside;
  }
  return inside;
}
