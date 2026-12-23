// A small S3-compatible server for the browser test: path-style objects, presigned URLs that must carry a signature, and
// the CORS answers a browser needs to put a file from another origin (a real bucket needs the same policy set on it).
// It does not check signatures, so the test proves the browser flow and the page's policy, not R2.
import { createServer } from 'node:http';

const port = Number(process.env.FAKE_S3_PORT ?? 18095);
const bucket = process.env.FAKE_S3_BUCKET ?? 'alur';
const objects = new Map();
const cors = (req, res) => {
  res.setHeader('Access-Control-Allow-Origin', req.headers.origin ?? '*');
  res.setHeader('Access-Control-Allow-Methods', 'GET, PUT, HEAD, DELETE');
  res.setHeader('Access-Control-Allow-Headers', req.headers['access-control-request-headers'] ?? '*');
  res.setHeader('Access-Control-Expose-Headers', 'Content-Disposition, Content-Length, ETag');
  res.setHeader('Vary', 'Origin');
};

createServer(async (req, res) => {
  cors(req, res);
  if (req.method === 'OPTIONS') return res.writeHead(204).end();
  const url = new URL(req.url, `http://127.0.0.1:${port}`);
  if (url.pathname === '/_objects') return res.writeHead(200, { 'Content-Type': 'application/json' }).end(JSON.stringify([...objects.keys()]));
  const prefix = `/${bucket}/`;
  if (!url.pathname.startsWith(prefix)) return res.writeHead(404).end();
  const key = decodeURIComponent(url.pathname.slice(prefix.length));
  // heads and deletes come from the application, signed in a header; puts and gets from a browser with a signed query string
  if (!req.headers.authorization && !url.searchParams.get('X-Amz-Signature')) return res.writeHead(403).end();
  if (req.method === 'PUT') {
    const chunks = [];
    for await (const c of req) chunks.push(c);
    objects.set(key, { data: Buffer.concat(chunks), type: req.headers['content-type'] ?? 'application/octet-stream' });
    return res.writeHead(200, { ETag: '"fake"' }).end();
  }
  if (req.method === 'DELETE') {
    objects.delete(key);
    return res.writeHead(204).end();
  }
  const o = objects.get(key);
  if (!o) return res.writeHead(404).end();
  const headers = { 'Content-Type': o.type, 'Content-Length': o.data.length };
  const cd = url.searchParams.get('response-content-disposition');
  if (cd) headers['Content-Disposition'] = cd;
  res.writeHead(200, headers);
  res.end(req.method === 'HEAD' ? undefined : o.data);
}).listen(port, '127.0.0.1');
