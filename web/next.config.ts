import type { NextConfig } from "next";

const development = process.env.NODE_ENV === "development";

// Production is a static export embedded in the Go binary. In development the
// Next.js server forwards API calls to a locally running control plane.
const config: NextConfig = development
  ? { rewrites: async () => [{ source: "/api/:path*", destination: "http://127.0.0.1:8080/api/:path*" }] }
  : { output: "export" };

export default config;
