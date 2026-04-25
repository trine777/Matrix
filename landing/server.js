// Landing page backend — independent from Matrix core.
// Receives form submissions, creates Matrix tasks, stores orders.
//
// Usage:
//   MATRIX_API=https://matrix-os.fly.dev node server.js [port]
//
// Env vars:
//   MATRIX_API    — Matrix API base URL (required)
//   PORT          — listen port (default: 3000)
//   DATA_DIR      — directory for orders.json (default: ./data)

import http from "http";
import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const PORT = parseInt(process.env.PORT || "3000", 10);
const MATRIX_API = process.env.MATRIX_API || "http://localhost:8080";
// D34 admin auth: Bearer token + D27 triple headers required for /api/admin/*.
// MATRIX_ADMIN_TOKEN must be set in prod; absent → unauthenticated calls
// (will 401 once prod flips from warn → enforce mode).
const MATRIX_ADMIN_TOKEN = process.env.MATRIX_ADMIN_TOKEN || "";
const MATRIX_CALLER_ID = process.env.MATRIX_CALLER_ID || "landing-server";
const MATRIX_FRAMEWORK = process.env.MATRIX_FRAMEWORK || "node-fetch";
const MATRIX_MODEL = process.env.MATRIX_MODEL || "n/a";

function adminHeaders() {
  return {
    "Content-Type": "application/json",
    Authorization: MATRIX_ADMIN_TOKEN ? `Bearer ${MATRIX_ADMIN_TOKEN}` : "",
    "X-Caller-ID": MATRIX_CALLER_ID,
    "X-Framework": MATRIX_FRAMEWORK,
    "X-Model": MATRIX_MODEL,
  };
}
const DATA_DIR = process.env.DATA_DIR || path.join(__dirname, "data");
const KIMI_API_KEY = process.env.KIMI_API_KEY || "";
const KIMI_BASE_URL = "https://api.moonshot.cn/v1";

const PAYPAL_CLIENT_ID = process.env.PAYPAL_CLIENT_ID || "";
const PAYPAL_CLIENT_SECRET = process.env.PAYPAL_CLIENT_SECRET || "";
const PAYPAL_API = process.env.PAYPAL_API || "https://api-m.sandbox.paypal.com"; // switch to https://api-m.paypal.com for live

// --- PayPal API helpers ---

async function getPayPalAccessToken() {
  const auth = Buffer.from(`${PAYPAL_CLIENT_ID}:${PAYPAL_CLIENT_SECRET}`).toString("base64");
  const resp = await fetch(`${PAYPAL_API}/v1/oauth2/token`, {
    method: "POST",
    headers: { "Authorization": `Basic ${auth}`, "Content-Type": "application/x-www-form-urlencoded" },
    body: "grant_type=client_credentials",
  });
  const data = await resp.json();
  return data.access_token;
}

async function createPayPalOrder(orderId) {
  const token = await getPayPalAccessToken();
  const resp = await fetch(`${PAYPAL_API}/v2/checkout/orders`, {
    method: "POST",
    headers: { "Authorization": `Bearer ${token}`, "Content-Type": "application/json" },
    body: JSON.stringify({
      intent: "CAPTURE",
      purchase_units: [{
        reference_id: orderId,
        amount: { currency_code: "USD", value: "5.00" },
        description: "SEO Article — " + orderId,
      }],
    }),
  });
  return resp.json();
}

async function capturePayPalOrder(paypalOrderId) {
  const token = await getPayPalAccessToken();
  const resp = await fetch(`${PAYPAL_API}/v2/checkout/orders/${paypalOrderId}/capture`, {
    method: "POST",
    headers: { "Authorization": `Bearer ${token}`, "Content-Type": "application/json" },
  });
  return resp.json();
}

// Ensure data directory exists
if (!fs.existsSync(DATA_DIR)) fs.mkdirSync(DATA_DIR, { recursive: true });

const ORDERS_FILE = path.join(DATA_DIR, "orders.json");

// --- Minimal Markdown to HTML (zero deps) ---

function markdownToHtml(md) {
  return md
    .replace(/^### (.+)$/gm, "<h3>$1</h3>")
    .replace(/^## (.+)$/gm, "<h2>$1</h2>")
    .replace(/^# (.+)$/gm, "<h1>$1</h1>")
    .replace(/\*\*(.+?)\*\*/g, "<strong>$1</strong>")
    .replace(/\*(.+?)\*/g, "<em>$1</em>")
    .replace(/`([^`]+)`/g, "<code>$1</code>")
    .replace(/^\- (.+)$/gm, "<li>$1</li>")
    .replace(/^(\d+)\. (.+)$/gm, "<li>$2</li>")
    .replace(/(<li>.*<\/li>\n?)+/gs, m => `<ul>${m}</ul>`)
    .replace(/\[([^\]]+)\]\(([^)]+)\)/g, '<a href="$2">$1</a>')
    .replace(/^(?!<[hulo]|<li|<a|$)(.+)$/gm, "<p>$1</p>")
    .replace(/\n{2,}/g, "\n");
}

function blogLayout(title, content) {
  return `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>${title}</title>
<link rel="preconnect" href="https://fonts.googleapis.com">
<link href="https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600;700;800&display=swap" rel="stylesheet">
<style>
*,*::before,*::after{margin:0;padding:0;box-sizing:border-box}
body{font-family:"Inter",-apple-system,sans-serif;background:#F8FAFC;color:#0F172A;line-height:1.8;-webkit-font-smoothing:antialiased}
header{background:rgba(248,250,252,0.85);backdrop-filter:blur(16px);border-bottom:1px solid rgba(226,232,240,0.6);padding:14px 0;position:sticky;top:0;z-index:100}
.container{max-width:720px;margin:0 auto;padding:0 24px}
.header-inner{display:flex;justify-content:space-between;align-items:center;max-width:720px;margin:0 auto;padding:0 24px}
.logo{font-size:15px;font-weight:600;letter-spacing:1.5px;color:#64748B;text-decoration:none}
.logo span{color:#1E40AF}
nav a{font-size:14px;color:#1E40AF;text-decoration:none;font-weight:500}
.blog-list{padding:64px 0}
.blog-list h1{font-size:36px;font-weight:800;margin-bottom:40px;letter-spacing:-0.5px}
.blog-card{margin-bottom:24px;padding:28px;background:#fff;border:1px solid #E2E8F0;border-radius:12px;transition:box-shadow 0.2s,transform 0.2s}
.blog-card:hover{box-shadow:0 8px 24px rgba(15,23,42,0.08);transform:translateY(-2px)}
.blog-card a{text-decoration:none;color:inherit}
.blog-card h2{font-size:20px;font-weight:700;margin-bottom:8px;color:#0F172A}
.blog-card p{font-size:15px;color:#64748B;margin-bottom:8px;line-height:1.6}
.blog-card time{font-size:13px;color:#94A3B8}
.blog-article{padding:64px 0 80px}
.blog-article h1{font-size:36px;font-weight:800;line-height:1.2;margin-bottom:24px;letter-spacing:-0.5px}
.blog-article h2{font-size:26px;font-weight:700;margin:40px 0 16px;letter-spacing:-0.2px}
.blog-article h3{font-size:20px;font-weight:600;margin:32px 0 12px}
.blog-article p{font-size:16px;margin-bottom:16px;color:#334155}
.blog-article ul,.blog-article ol{margin:0 0 16px 24px}
.blog-article li{font-size:16px;color:#334155;margin-bottom:6px}
.blog-article strong{color:#0F172A}
.blog-article code{background:#F1F5F9;padding:2px 6px;border-radius:4px;font-size:14px}
.blog-article hr{border:none;border-top:1px solid #E2E8F0;margin:48px 0 24px}
.blog-cta{font-size:16px;color:#64748B}
.blog-cta a{color:#1E40AF;font-weight:600;text-decoration:none}
footer{padding:28px 0;text-align:center;font-size:13px;color:#94A3B8;border-top:1px solid #E2E8F0}
</style>
</head>
<body>
<header><div class="header-inner"><a href="/" class="logo">WINDBORNE<span>OS</span></a><nav><a href="/blog">Blog</a></nav></div></header>
<main><div class="container">${content}</div></main>
<footer><div class="container">WindborneOS &copy; 2026</div></footer>
</body>
</html>`;
}

// --- Order storage (JSON file, good enough for 100 orders) ---

function loadOrders() {
  if (!fs.existsSync(ORDERS_FILE)) return [];
  return JSON.parse(fs.readFileSync(ORDERS_FILE, "utf-8"));
}

function saveOrder(order) {
  const orders = loadOrders();
  orders.push(order);
  fs.writeFileSync(ORDERS_FILE, JSON.stringify(orders, null, 2));
}

function getOrderCount() {
  return loadOrders().length;
}

// --- Matrix API client ---

async function createMatrixTask(order) {
  const taskId = `task-landing-${order.order_id}`;
  const idempotencyKey = `ik-landing-${order.order_id}`;

  // create-task
  const createResp = await fetch(`${MATRIX_API}/api/admin/create-task`, {
    method: "POST",
    headers: adminHeaders(),
    body: JSON.stringify({
      task_id: taskId,
      task_type: "seo_content",
      requester_id: `landing:${order.email}`,
      idempotency_key: idempotencyKey,
      input_payload: {
        topic: order.topic,
        keywords: order.keywords || "",
        audience: order.audience,
        language: order.language,
        style: order.style || "professional",
        word_count: parseInt(order.word_count || "3000", 10),
        company: order.company || "",
        brand_voice: order.brand_voice || "",
        notes: order.notes || "",
        source: "landing_page",
        email: order.email,
        ...(order.reference_files && order.reference_files.length > 0
          ? { reference_files: order.reference_files }
          : {}),
      },
    }),
  });

  if (!createResp.ok) {
    const err = await createResp.text();
    throw new Error(`create-task failed: ${createResp.status} ${err}`);
  }

  // accept-task
  const acceptResp = await fetch(`${MATRIX_API}/api/admin/accept-task`, {
    method: "POST",
    headers: adminHeaders(),
    body: JSON.stringify({
      task_id: taskId,
      room_definition_id: "room-seo-engine-v1",
    }),
  });

  if (!acceptResp.ok) {
    console.error(`accept-task failed: ${acceptResp.status} ${await acceptResp.text()}`);
  }

  return taskId;
}

// --- HTTP Server ---

const MIME_TYPES = {
  ".html": "text/html; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".js": "application/javascript; charset=utf-8",
  ".json": "application/json",
  ".png": "image/png",
  ".jpg": "image/jpeg",
  ".svg": "image/svg+xml",
  ".ico": "image/x-icon",
};

function serveStatic(res, filePath) {
  const fullPath = path.join(__dirname, filePath);
  if (!fs.existsSync(fullPath)) {
    res.writeHead(404);
    res.end("Not Found");
    return;
  }
  const ext = path.extname(fullPath);
  const contentType = MIME_TYPES[ext] || "application/octet-stream";
  const content = fs.readFileSync(fullPath);
  res.writeHead(200, { "Content-Type": contentType });
  res.end(content);
}

const server = http.createServer(async (req, res) => {
  // CORS headers
  res.setHeader("Access-Control-Allow-Origin", "*");
  res.setHeader("Access-Control-Allow-Methods", "GET, POST, OPTIONS");
  res.setHeader("Access-Control-Allow-Headers", "Content-Type");

  if (req.method === "OPTIONS") {
    res.writeHead(204);
    res.end();
    return;
  }

  // --- API: submit order ---
  if (req.method === "POST" && req.url === "/api/landing/submit") {
    const chunks = [];
    req.on("data", (chunk) => chunks.push(chunk));
    req.on("end", async () => {
      try {
        const raw = Buffer.concat(chunks);
        if (raw.length > 10 * 1024 * 1024) {
          res.writeHead(413, { "Content-Type": "application/json" });
          res.end(JSON.stringify({ detail: "Payload too large (max 10MB)" }));
          return;
        }
        const data = JSON.parse(raw.toString("utf-8"));

        // Validate required fields (only topic + email)
        if (!data.topic || !data.email) {
          res.writeHead(400, { "Content-Type": "application/json" });
          res.end(JSON.stringify({ detail: "Missing required fields: topic, email" }));
          return;
        }
        // Auto-fill defaults for optional fields
        data.language = data.language || "en";
        data.audience = data.audience || "auto";
        data.style = data.style || "professional";
        data.word_count = data.word_count || "4000";

        // Email format check
        if (!data.email.includes("@")) {
          res.writeHead(400, { "Content-Type": "application/json" });
          res.end(JSON.stringify({ detail: "Invalid email format" }));
          return;
        }

        // Check quota
        const count = getOrderCount();
        if (count >= 300) {
          res.writeHead(429, { "Content-Type": "application/json" });
          res.end(JSON.stringify({ detail: "Pilot quota reached. Stay tuned for pricing.", quota_reached: true }));
          return;
        }

        // Generate order ID
        const orderId = `order-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`;

        // Save attachments to disk + extract text content for Matrix
        let attachmentMeta = [];
        let referenceFiles = []; // text content to pass into Matrix task
        if (Array.isArray(data.attachments) && data.attachments.length > 0) {
          const attDir = path.join(DATA_DIR, "attachments", orderId);
          fs.mkdirSync(attDir, { recursive: true });
          for (const att of data.attachments) {
            if (!att.name || !att.data) continue;
            const safeName = att.name.replace(/[^a-zA-Z0-9._-]/g, "_").slice(0, 100);
            const match = att.data.match(/^data:[^;]+;base64,(.+)$/);
            if (match) {
              const buf = Buffer.from(match[1], "base64");
              fs.writeFileSync(path.join(attDir, safeName), buf);
              attachmentMeta.push({ name: att.name, size: att.size || 0, saved: safeName });
              // Include text files (≤100KB) as reference for the agent
              const isText = /\.(md|txt|csv)$/i.test(att.name);
              if (isText && buf.length <= 100 * 1024) {
                referenceFiles.push({ name: att.name, content: buf.toString("utf-8") });
              }
            }
          }
          delete data.attachments;
        }

        // Create Matrix task
        let taskId = null;
        try {
          taskId = await createMatrixTask({ order_id: orderId, ...data, reference_files: referenceFiles });
        } catch (err) {
          console.error("Matrix task creation failed:", err.message);
          // Still save the order — task can be created manually later
        }

        // Save order
        const order = {
          order_id: orderId,
          task_id: taskId,
          email: data.email,
          topic: data.topic,
          audience: data.audience,
          language: data.language,
          style: data.style || "professional",
          word_count: data.word_count || "3000",
          company: data.company || "",
          brand_voice: data.brand_voice || "",
          notes: data.notes || "",
          attachments: attachmentMeta,
          status: taskId ? "task_created" : "pending",
          created_at: new Date().toISOString(),
        };
        saveOrder(order);

        console.log(`[ORDER] ${orderId} | ${data.email} | ${data.topic.substring(0, 50)} | task=${taskId || "pending"}`);

        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(JSON.stringify({
          order_id: orderId,
          task_id: taskId,
          status: taskId ? "task_created" : "pending",
        }));
      } catch (err) {
        console.error("Submit error:", err);
        res.writeHead(500, { "Content-Type": "application/json" });
        res.end(JSON.stringify({ detail: "Internal error: " + err.message }));
      }
    });
    return;
  }

  // --- API: list orders (token-protected) ---
  if (req.method === "GET" && req.url.startsWith("/api/landing/orders")) {
    const ADMIN_TOKEN = process.env.ADMIN_TOKEN || "windborne-local-dev";
    const authHeader = req.headers["authorization"] || "";
    if (authHeader !== `Bearer ${ADMIN_TOKEN}`) {
      res.writeHead(401, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ detail: "unauthorized" }));
      return;
    }
    const orders = loadOrders();
    res.writeHead(200, { "Content-Type": "application/json" });
    res.end(JSON.stringify({ count: orders.length, quota: 300, orders }));
    return;
  }

  // --- PayPal: create order ---
  if (req.method === "POST" && req.url === "/api/paypal/create-order") {
    const chunks = [];
    req.on("data", c => chunks.push(c));
    req.on("end", async () => {
      try {
        const { order_id } = JSON.parse(Buffer.concat(chunks).toString());
        const ppOrder = await createPayPalOrder(order_id);
        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(JSON.stringify({ id: ppOrder.id }));
      } catch (err) {
        console.error("PayPal create error:", err);
        res.writeHead(500, { "Content-Type": "application/json" });
        res.end(JSON.stringify({ detail: err.message }));
      }
    });
    return;
  }

  // --- PayPal: capture order ---
  if (req.method === "POST" && req.url === "/api/paypal/capture-order") {
    const chunks = [];
    req.on("data", c => chunks.push(c));
    req.on("end", async () => {
      try {
        const { paypal_order_id, order_id } = JSON.parse(Buffer.concat(chunks).toString());
        const capture = await capturePayPalOrder(paypal_order_id);
        if (capture.status === "COMPLETED") {
          // Update order status to paid
          const orders = loadOrders();
          const order = orders.find(o => o.order_id === order_id);
          if (order) {
            order.status = "paid";
            order.paypal_order_id = paypal_order_id;
            order.paid_at = new Date().toISOString();
            fs.writeFileSync(ORDERS_FILE, JSON.stringify(orders, null, 2));
            console.log(`[PAID] ${order_id} | PayPal: ${paypal_order_id}`);
          }
        }
        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(JSON.stringify({ status: capture.status, order_id }));
      } catch (err) {
        console.error("PayPal capture error:", err);
        res.writeHead(500, { "Content-Type": "application/json" });
        res.end(JSON.stringify({ detail: err.message }));
      }
    });
    return;
  }

  // --- Order status page ---
  if (req.method === "GET" && req.url.startsWith("/order/")) {
    const orderId = req.url.split("/order/")[1].split("?")[0];
    const orders = loadOrders();
    const order = orders.find(o => o.order_id === orderId);
    if (!order) {
      res.writeHead(404, { "Content-Type": "text/html; charset=utf-8" });
      res.end(blogLayout("Order Not Found", '<div style="padding:80px 0;text-align:center"><h1>Order Not Found</h1><p>Check your order ID and try again.</p></div>'));
      return;
    }
    // Collect all versions
    const allTaskIds = order.versions && order.versions.length > 0
      ? order.versions
      : (order.task_id ? [order.task_id] : []);
    const versions = []; // [{version, taskId, content}]
    let taskStatus = order.status;

    for (let i = 0; i < allTaskIds.length; i++) {
      const tid = allTaskIds[i];
      try {
        const dlResp = await fetch(`${MATRIX_API}/api/review/deliverable/${tid}/download`);
        if (dlResp.ok) {
          const content = await dlResp.text();
          versions.push({ version: i + 1, taskId: tid, content });
          taskStatus = "delivered";
        }
      } catch {}
    }
    // Check latest task status if no deliverable yet
    if (versions.length === 0 && allTaskIds.length > 0) {
      try {
        const stResp = await fetch(`${MATRIX_API}/api/review/status/${allTaskIds[allTaskIds.length - 1]}`);
        if (stResp.ok) {
          const st = await stResp.json();
          taskStatus = st.status || taskStatus;
        }
      } catch {}
    }
    // Render order page
    let statusBadge, bodyHtml;
    if (versions.length > 0) {
      statusBadge = '<span style="background:#ECFDF5;color:#059669;padding:4px 12px;border-radius:4px;font-size:13px;font-weight:600">Ready</span>';

      // Version tabs
      const versionTabs = versions.map((v, i) => {
        const label = v.version === 1 ? 'Original' : `Revision ${v.version - 1}`;
        const active = i === versions.length - 1;
        return `<button onclick="showVersion(${i})" class="vtab" id="vtab-${i}" style="padding:8px 16px;border:1px solid ${active ? '#1E40AF' : '#E2E8F0'};background:${active ? '#EFF6FF' : '#fff'};border-radius:6px;cursor:pointer;font-size:13px;font-weight:${active ? '600' : '400'};color:${active ? '#1E40AF' : '#64748B'}">${label}</button>`;
      }).join('');

      const versionPanels = versions.map((v, i) => {
        const active = i === versions.length - 1;
        const previewHtml = markdownToHtml(v.content);
        return `<div id="vpanel-${i}" style="display:${active ? 'block' : 'none'}">
          <div style="display:flex;gap:12px;margin-bottom:24px">
            <a href="/api/order/${order.order_id}/download?v=${v.version}" style="background:#1E40AF;color:#fff;padding:8px 20px;border-radius:8px;text-decoration:none;font-weight:600;font-size:13px">Download v${v.version}</a>
            <span style="color:#94A3B8;font-size:13px;line-height:36px">${v.content.split(/\s+/).length} words</span>
          </div>
          <div style="background:#fff;border:1px solid #E2E8F0;border-radius:12px;padding:32px">${previewHtml}</div>
        </div>`;
      }).join('');

      const revisionsUsed = (order.revisions || []).length;
      let revisionSection;
      if (revisionsUsed >= 2) {
        revisionSection = '<p style="color:#64748B">All 2 revision rounds used.</p>';
      } else if (order.status === "revision_requested") {
        revisionSection = '<p style="color:#92400E;background:#FEF3C7;padding:10px 16px;border-radius:8px">Revision request submitted. We are working on it.</p>';
      } else {
        revisionSection = `<h3 style="font-size:16px;margin-bottom:12px">Request a Revision (${2 - revisionsUsed} remaining)</h3>
          <form action="/api/order/${order.order_id}/revision" method="POST">
            <textarea name="feedback" rows="4" placeholder="What would you like changed?" style="width:100%;padding:10px;border:1px solid #E2E8F0;border-radius:8px;font-size:14px;font-family:inherit;margin-bottom:12px"></textarea>
            <button type="submit" style="background:#1E40AF;color:#fff;border:none;padding:10px 24px;border-radius:8px;font-weight:600;cursor:pointer;font-size:14px">Submit Revision Request</button>
          </form>`;
      }

      bodyHtml = `
        <div style="padding:64px 0">
          <div style="display:flex;align-items:center;gap:12px;margin-bottom:8px">
            <h1 style="font-size:24px;font-weight:700">Order: ${order.order_id}</h1>
            ${statusBadge}
            <span style="color:#94A3B8;font-size:13px">${versions.length} version${versions.length > 1 ? 's' : ''}</span>
          </div>
          <p style="color:#64748B;margin-bottom:24px">Topic: ${order.topic}</p>
          <div style="display:flex;gap:8px;margin-bottom:24px">${versionTabs}</div>
          ${versionPanels}
          <div style="background:#F8FAFC;border:1px solid #E2E8F0;border-radius:12px;padding:24px;margin-top:32px">
            ${revisionSection}
          </div>
        </div>
        <script>
        function showVersion(idx) {
          document.querySelectorAll('[id^="vpanel-"]').forEach(function(el) { el.style.display = 'none'; });
          document.querySelectorAll('.vtab').forEach(function(el) { el.style.border = '1px solid #E2E8F0'; el.style.background = '#fff'; el.style.fontWeight = '400'; el.style.color = '#64748B'; });
          document.getElementById('vpanel-' + idx).style.display = 'block';
          var tab = document.getElementById('vtab-' + idx);
          tab.style.border = '1px solid #1E40AF'; tab.style.background = '#EFF6FF'; tab.style.fontWeight = '600'; tab.style.color = '#1E40AF';
        }
        </script>`;
    } else {
      const statusMap = {
        task_created: "In Production",
        pending: "Pending Payment",
        pending_review: "Under Review",
        in_progress: "In Production",
      };
      const label = statusMap[taskStatus] || taskStatus;
      statusBadge = '<span style="background:#FEF3C7;color:#92400E;padding:4px 12px;border-radius:4px;font-size:13px;font-weight:600">' + label + '</span>';
      bodyHtml = `
        <div style="padding:80px 0;text-align:center">
          <div style="display:flex;align-items:center;justify-content:center;gap:12px;margin-bottom:8px">
            <h1 style="font-size:24px;font-weight:700">Order: ${order.order_id}</h1>
            ${statusBadge}
          </div>
          <p style="color:#64748B;margin-bottom:16px">Topic: ${order.topic}</p>
          <p style="color:#64748B">Your article is being produced. Check back in a few hours.</p>
          <p style="color:#94A3B8;font-size:13px;margin-top:24px">Bookmark this page — your article will appear here when ready.</p>
        </div>`;
    }
    res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
    res.end(blogLayout("Order " + order.order_id, bodyHtml));
    return;
  }

  // --- Order download API ---
  if (req.method === "GET" && req.url.startsWith("/api/order/") && req.url.includes("/download")) {
    const urlParts = req.url.split("?");
    const orderId = urlParts[0].split("/api/order/")[1].split("/download")[0];
    const params = new URLSearchParams(urlParts[1] || "");
    const versionNum = parseInt(params.get("v") || "0", 10);

    const orders = loadOrders();
    const order = orders.find(o => o.order_id === orderId);
    if (!order) { res.writeHead(404); res.end("Not found"); return; }

    // Determine which task_id to download
    const allTaskIds = order.versions && order.versions.length > 0
      ? order.versions : (order.task_id ? [order.task_id] : []);
    const targetTaskId = versionNum > 0 && versionNum <= allTaskIds.length
      ? allTaskIds[versionNum - 1]
      : allTaskIds[allTaskIds.length - 1];

    if (!targetTaskId) { res.writeHead(404); res.end("Not found"); return; }

    try {
      const dlResp = await fetch(`${MATRIX_API}/api/review/deliverable/${targetTaskId}/download`);
      if (dlResp.ok) {
        const md = await dlResp.text();
        const filename = versionNum > 1 ? `${orderId}-v${versionNum}.md` : `${orderId}.md`;
        res.writeHead(200, {
          "Content-Type": "text/markdown; charset=utf-8",
          "Content-Disposition": `attachment; filename="${filename}"`,
        });
        res.end(md);
        return;
      }
    } catch {}
    res.writeHead(404);
    res.end("Article not ready yet");
    return;
  }

  // --- Order revision API ---
  if (req.method === "POST" && req.url.startsWith("/api/order/") && req.url.endsWith("/revision")) {
    const orderId = req.url.split("/api/order/")[1].split("/revision")[0];
    const chunks = [];
    req.on("data", c => chunks.push(c));
    req.on("end", () => {
      const body = Buffer.concat(chunks).toString();
      const params = new URLSearchParams(body);
      const feedback = params.get("feedback") || "";

      const orders = loadOrders();
      const order = orders.find(o => o.order_id === orderId);
      if (!order) {
        res.writeHead(404, { "Content-Type": "text/html" });
        res.end("Order not found");
        return;
      }

      // Track revisions
      if (!order.revisions) order.revisions = [];
      if (order.revisions.length >= 2) {
        res.writeHead(302, { "Location": `/order/${orderId}?msg=no_revisions_left` });
        res.end();
        return;
      }

      order.revisions.push({ feedback, submitted_at: new Date().toISOString() });
      order.status = "revision_requested";
      fs.writeFileSync(ORDERS_FILE, JSON.stringify(orders, null, 2));

      console.log(`[REVISION] ${orderId} | #${order.revisions.length} | ${feedback.substring(0, 80)}`);

      res.writeHead(302, { "Location": `/order/${orderId}?msg=revision_submitted` });
      res.end();
    });
    return;
  }

  // --- Order version API (called by poller after revision) ---
  if (req.method === "POST" && req.url.startsWith("/api/order/") && req.url.endsWith("/version")) {
    const ADMIN_TOKEN = process.env.ADMIN_TOKEN || "windborne-local-dev";
    if ((req.headers["authorization"] || "") !== `Bearer ${ADMIN_TOKEN}`) {
      res.writeHead(401, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ detail: "unauthorized" }));
      return;
    }
    const orderId = req.url.split("/api/order/")[1].split("/version")[0];
    const chunks = [];
    req.on("data", c => chunks.push(c));
    req.on("end", () => {
      const { task_id, revision } = JSON.parse(Buffer.concat(chunks).toString());
      const orders = loadOrders();
      const order = orders.find(o => o.order_id === orderId);
      if (!order) { res.writeHead(404); res.end("Not found"); return; }
      if (!order.versions) order.versions = [order.task_id]; // v1 = original
      order.versions.push(task_id);
      order.status = "delivered";
      fs.writeFileSync(ORDERS_FILE, JSON.stringify(orders, null, 2));
      console.log(`[VERSION] ${orderId} v${order.versions.length}: ${task_id}`);
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ ok: true, version: order.versions.length }));
    });
    return;
  }

  // --- SEO: robots.txt + sitemap.xml ---
  if (req.method === "GET" && req.url === "/robots.txt") {
    const blogDir = path.join(__dirname, "blog");
    const slugs = fs.existsSync(blogDir)
      ? fs.readdirSync(blogDir).filter(f => f.endsWith(".md")).map(f => f.replace(/\.md$/, ""))
      : [];
    let txt = "User-agent: *\nAllow: /\n\nSitemap: https://windborneos.com/sitemap.xml\n";
    res.writeHead(200, { "Content-Type": "text/plain; charset=utf-8" });
    res.end(txt);
    return;
  }

  if (req.method === "GET" && req.url === "/sitemap.xml") {
    const blogDir = path.join(__dirname, "blog");
    const articles = fs.existsSync(blogDir)
      ? fs.readdirSync(blogDir).filter(f => f.endsWith(".md")).map(f => {
          const content = fs.readFileSync(path.join(blogDir, f), "utf-8");
          const metaMatch = content.match(/^<!--\s*(\{.+?\})\s*-->/s);
          let date = new Date().toISOString().split("T")[0];
          if (metaMatch) try { date = JSON.parse(metaMatch[1]).date || date; } catch {}
          return { slug: f.replace(/\.md$/, ""), date };
        })
      : [];
    const urls = [
      `  <url><loc>https://windborneos.com/</loc><changefreq>weekly</changefreq><priority>1.0</priority></url>`,
      `  <url><loc>https://windborneos.com/blog</loc><changefreq>weekly</changefreq><priority>0.8</priority></url>`,
      ...articles.map(a =>
        `  <url><loc>https://windborneos.com/blog/${a.slug}</loc><lastmod>${a.date}</lastmod><changefreq>monthly</changefreq><priority>0.7</priority></url>`
      )
    ];
    const xml = `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${urls.join("\n")}\n</urlset>`;
    res.writeHead(200, { "Content-Type": "application/xml; charset=utf-8" });
    res.end(xml);
    return;
  }

  // --- Blog ---
  if (req.method === "GET" && req.url.startsWith("/blog")) {
    const urlPath = req.url.split("?")[0].replace(/\/$/, "");
    if (urlPath === "/blog" || urlPath === "/blog/index") {
      // Blog index — list all articles
      const blogDir = path.join(__dirname, "blog");
      const articles = [];
      if (fs.existsSync(blogDir)) {
        for (const file of fs.readdirSync(blogDir)) {
          if (!file.endsWith(".md")) continue;
          const content = fs.readFileSync(path.join(blogDir, file), "utf-8");
          const slug = file.replace(/\.md$/, "");
          const titleMatch = content.match(/^#\s+(.+)/m);
          const metaMatch = content.match(/^<!--\s*(.+?)\s*-->/s);
          let meta = {};
          if (metaMatch) try { meta = JSON.parse(metaMatch[1]); } catch {}
          articles.push({
            slug,
            title: titleMatch ? titleMatch[1] : slug,
            description: meta.description || "",
            date: meta.date || "",
          });
        }
        articles.sort((a, b) => b.date.localeCompare(a.date));
      }
      const listHtml = articles.map(a =>
        `<article class="blog-card"><a href="/blog/${a.slug}"><h2>${a.title}</h2><p>${a.description}</p><time>${a.date}</time></a></article>`
      ).join("\n");
      const html = blogLayout("Blog — WindborneOS", `<div class="blog-list"><h1>Blog</h1>${listHtml}</div>`);
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
      res.end(html);
      return;
    }
    // Single article
    const slug = urlPath.replace("/blog/", "");
    const mdPath = path.join(__dirname, "blog", slug + ".md");
    if (fs.existsSync(mdPath)) {
      const raw = fs.readFileSync(mdPath, "utf-8");
      const bodyMd = raw.replace(/^<!--[\s\S]*?-->\n?/, ""); // strip front matter
      const titleMatch = bodyMd.match(/^#\s+(.+)/m);
      const title = titleMatch ? titleMatch[1] : slug;
      const articleHtml = markdownToHtml(bodyMd);
      const html = blogLayout(title + " — WindborneOS", `<article class="blog-article">${articleHtml}<hr><p class="blog-cta">Need SEO content like this? <a href="/#form">Get your first article free</a>.</p></article>`);
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
      res.end(html);
    } else {
      res.writeHead(404);
      res.end("Article not found");
    }
    return;
  }

  // --- Static files ---
  if (req.method === "GET") {
    const urlPath = req.url.split("?")[0];
    if (urlPath === "/" || urlPath === "/index.html") {
      serveStatic(res, "index.html");
    } else {
      serveStatic(res, urlPath);
    }
    return;
  }

  res.writeHead(404);
  res.end("Not Found");
});

server.listen(PORT, () => {
  console.log(`Landing server on :${PORT}`);
  console.log(`  Matrix API: ${MATRIX_API}`);
  console.log(`  Orders: ${ORDERS_FILE}`);
  console.log(`  Quota: ${getOrderCount()}/300`);
});
