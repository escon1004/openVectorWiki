const crypto = require('crypto');
const fs = require('fs');
const http = require('http');
const path = require('path');
const { execFile, spawn } = require('child_process');

const root = process.env.ADDON_DIR || '/data';
const key = process.env.ADDON_KEY || '';
const wiki_url = process.env.WIKI_URL || 'http://wiki:3000';
const protocol = process.env.GIT_ALLOW_PROTOCOL || 'https';
const state_file = path.join(root, 'addons.json');
const name_regex = /^[a-z0-9][a-z0-9_-]{0,31}$/;
const field_regex = /^[A-Z][A-Z0-9_]{0,63}$/;
const reserved = new Set(['PATH', 'HOME', 'HOST', 'PORT', 'DATA_DIR', 'BASE_PATH', 'WIKI_URL', 'WIKI_PUBLIC_URL', 'NODE_OPTIONS', 'NODE_PATH', 'LD_PRELOAD', 'LD_LIBRARY_PATH', 'ADDON_KEY']);
const run_list = new Map();
const install_list = new Map();
const busy_list = new Set();
let next_port = 20000;

if (!key) {
    console.error('ADDON_KEY is missing');
    process.exit(1);
}
fs.mkdirSync(path.join(root, 'addons'), { recursive: true });
const addon_list = fs.existsSync(state_file) ? JSON.parse(fs.readFileSync(state_file, 'utf8')) : {};

class Addon_error extends Error {}

function Save_state() {
    fs.writeFileSync(state_file + '.tmp', JSON.stringify(addon_list), { mode: 0o600 });
    fs.renameSync(state_file + '.tmp', state_file);
}

function Code_dir(name) {
    return path.join(root, 'addons', name, 'code');
}

function Git(args) {
    return new Promise((resolve, reject) => {
        execFile('git', args, {
            timeout: 180000,
            maxBuffer: 1 << 20,
            env: { PATH: process.env.PATH, HOME: '/tmp', GIT_TERMINAL_PROMPT: '0', GIT_ALLOW_PROTOCOL: protocol },
        }, (error, output) => error ? reject(new Addon_error('git')) : resolve(output.trim()));
    });
}

function Read_manifest(directory) {
    let manifest;
    try {
        manifest = JSON.parse(fs.readFileSync(path.join(directory, 'addon.json'), 'utf8'));
    } catch {
        throw new Addon_error('manifest');
    }
    const fields = manifest.fields ?? [];
    const valid = name_regex.test(manifest.name) &&
        typeof manifest.title === 'string' && manifest.title.trim() !== '' && manifest.title.length <= 100 && !/[\r\n]/.test(manifest.title) &&
        typeof manifest.start === 'string' && Array.isArray(fields) &&
        fields.every(field => field_regex.test(field?.key) && !reserved.has(field.key) && typeof field.label === 'string' && ['text', 'number', 'password', 'checkbox'].includes(field.type));
    if (!valid) throw new Addon_error('manifest');

    let start;
    try {
        start = fs.realpathSync(path.join(directory, manifest.start));
    } catch {
        throw new Addon_error('manifest');
    }
    if (!start.startsWith(fs.realpathSync(directory) + path.sep)) throw new Addon_error('manifest');
    return { name: manifest.name, title: manifest.title.trim(), start, vector: manifest.vector === true, fields };
}

function Start_addon(name) {
    const addon = addon_list[name];
    if (!addon?.on || run_list.has(name)) return;

    let manifest;
    try {
        manifest = Read_manifest(Code_dir(name));
    } catch {
        addon.failed = true;
        return;
    }
    const data_dir = path.join(root, 'addons', name, 'data');
    fs.mkdirSync(data_dir, { recursive: true });

    const values = {};
    for (const field of manifest.fields) {
        values[field.key] = addon.values?.[field.key] ?? String(field.default ?? '');
    }
    const port = next_port;
    next_port = next_port >= 29999 ? 20000 : next_port + 1;
    const child = spawn(process.execPath, [manifest.start], {
        cwd: Code_dir(name),
        detached: true,
        stdio: ['ignore', 'pipe', 'pipe'],
        env: {
            ...values,
            ...(manifest.vector && addon.shared ? addon.shared_values : {}),
            PATH: process.env.PATH,
            HOME: '/tmp',
            HOST: '127.0.0.1',
            PORT: String(port),
            DATA_DIR: data_dir,
            BASE_PATH: '',
            WIKI_URL: wiki_url,
            WIKI_PUBLIC_URL: '',
        },
    });
    const run = { child, port, started: Date.now(), stopping: false };
    run_list.set(name, run);
    for (const stream of [child.stdout, child.stderr]) {
        stream.on('data', data => process.stdout.write(data.toString().replace(/^(?=.)/gm, `[${name}] `)));
    }
    child.on('error', () => {});
    run.exited = new Promise(resolve => child.on('close', () => {
        Kill_group(child, 'SIGKILL');
        run_list.delete(name);
        resolve();
        if (!run.stopping && addon_list[name]) {
            addon_list[name].failed = true;
            setTimeout(() => Start_addon(name), 30000);
        }
    }));
    setTimeout(() => {
        if (run_list.get(name) === run) delete addon.failed;
    }, 5000);
}

function Kill_group(child, signal) {
    try {
        process.kill(-child.pid, signal);
    } catch {}
}

async function Stop_addon(name) {
    const run = run_list.get(name);
    if (!run) return;
    run.stopping = true;
    Kill_group(run.child, 'SIGTERM');
    const timer = setTimeout(() => Kill_group(run.child, 'SIGKILL'), 5000);
    await run.exited;
    clearTimeout(timer);
}

async function Install_addon(url) {
    const temporary = fs.mkdtempSync(path.join(root, 'install-'));
    try {
        await Git(['clone', '--depth', '1', '--', url, path.join(temporary, 'code')]);
        const manifest = Read_manifest(path.join(temporary, 'code'));
        if (addon_list[manifest.name]) throw new Addon_error('exist');
        fs.mkdirSync(path.join(root, 'addons', manifest.name), { recursive: true });
        fs.renameSync(path.join(temporary, 'code'), Code_dir(manifest.name));
        addon_list[manifest.name] = {
            url,
            commit: await Git(['-C', Code_dir(manifest.name), 'rev-parse', '--short=7', 'HEAD']),
            on: true,
            menu: manifest.title,
            shared: false,
            shared_values: {},
            values: {},
        };
        Save_state();
        Start_addon(manifest.name);
        install_list.delete(url);
    } catch (error) {
        install_list.set(url, { url, status: 'failed', error: error instanceof Addon_error ? error.message : 'install' });
        if (!(error instanceof Addon_error)) console.error(error.message);
    } finally {
        fs.rmSync(temporary, { recursive: true, force: true });
    }
}

async function Update_addon(name) {
    const directory = Code_dir(name);
    const before = await Git(['-C', directory, 'rev-parse', 'HEAD']);
    await Git(['-C', directory, 'fetch', '--depth', '1', 'origin', 'HEAD']);
    await Stop_addon(name);
    try {
        await Git(['-C', directory, 'reset', '--hard', 'FETCH_HEAD']);
        if (Read_manifest(directory).name !== name) throw new Addon_error('manifest');
    } catch (error) {
        await Git(['-C', directory, 'reset', '--hard', before]);
        Start_addon(name);
        throw error;
    }
    addon_list[name].commit = await Git(['-C', directory, 'rev-parse', '--short=7', 'HEAD']);
    Save_state();
}

function Describe_addon(name) {
    const addon = addon_list[name];
    let manifest = { title: name, vector: false, fields: [] };
    try {
        manifest = Read_manifest(Code_dir(name));
    } catch {}
    const status = busy_list.has(name) ? 'busy' : !addon.on ? 'stopped' : addon.failed || !run_list.has(name) ? 'failed' : 'running';
    return {
        name,
        title: manifest.title,
        url: addon.url,
        commit: addon.commit,
        status,
        menu: addon.menu,
        vector: manifest.vector,
        shared: addon.shared,
        fields: manifest.fields.map(field => ({
            key: field.key,
            label: field.label,
            type: field.type,
            value: field.type === 'password' ? '' : addon.values?.[field.key] ?? String(field.default ?? ''),
        })),
    };
}

async function Act_addon(name, action, body) {
    const addon = addon_list[name];
    if (!addon) throw new Addon_error('not exist');
    if (busy_list.has(name)) throw new Addon_error('busy');
    busy_list.add(name);
    try {
        if (action === 'update') {
            await Update_addon(name);
        } else if (action === 'setting') {
            const manifest = Read_manifest(Code_dir(name));
            const values = {};
            for (const field of manifest.fields) {
                const value = String(body.values?.[field.key] ?? '').slice(0, 2000);
                values[field.key] = field.type === 'password' && value === '' ? addon.values?.[field.key] ?? '' : value;
            }
            addon.values = values;
            addon.menu = String(body.menu ?? '').replace(/[\r\n]/g, ' ').trim().slice(0, 100);
            addon.shared = body.shared === true;
        } else if (action === 'start') {
            addon.on = true;
        } else if (action === 'stop') {
            addon.on = false;
        } else if (action !== 'restart' && action !== 'delete') {
            throw new Addon_error('invalid data');
        }

        addon.shared_values = addon.shared ? body.shared_values || {} : {};

        await Stop_addon(name);
        delete addon.failed;
        if (action === 'delete') {
            delete addon_list[name];
            Save_state();
            fs.rmSync(path.join(root, 'addons', name), { recursive: true, force: true });
            return;
        }
        if (action !== 'stop' && action !== 'setting') addon.on = true;
        Save_state();
        Start_addon(name);
    } finally {
        busy_list.delete(name);
    }
}

function Url_valid(url) {
    try {
        const parsed = new URL(url);
        return url.length <= 500 && protocol.split(':').includes(parsed.protocol.slice(0, -1)) && !parsed.username && !parsed.password;
    } catch {
        return false;
    }
}

function Key_valid(value) {
    const hash = data => crypto.createHash('sha256').update(data).digest();
    return crypto.timingSafeEqual(hash(String(value || '')), hash(key));
}

async function Read_body(request) {
    const chunks = [];
    let size = 0;
    for await (const chunk of request) {
        size += chunk.length;
        if (size > 1 << 20) throw new Addon_error('invalid data');
        chunks.push(chunk);
    }
    try {
        return JSON.parse(Buffer.concat(chunks).toString() || '{}');
    } catch {
        throw new Addon_error('invalid data');
    }
}

function Send(response, status, data) {
    response.writeHead(status, { 'content-type': 'application/json' });
    response.end(JSON.stringify(data));
}

function Proxy(request, response, name, target) {
    const run = run_list.get(name);
    if (!run) return Send(response, 503, { error: 'not running' });
    const headers = { ...request.headers };
    for (const header of ['x-addon-key', 'cookie', 'authorization', 'connection', 'upgrade']) delete headers[header];
    const forward = http.request({ host: '127.0.0.1', port: run.port, method: request.method, path: target, headers }, answer => {
        response.writeHead(answer.statusCode, answer.headers);
        answer.pipe(response);
        answer.on('error', () => response.destroy());
    });
    forward.setTimeout(60000, () => forward.destroy());
    forward.on('error', () => response.headersSent ? response.destroy() : Send(response, 502, { error: 'not ready' }));
    response.on('close', () => forward.destroy());
    request.pipe(forward);
}

http.createServer(async (request, response) => {
    try {
        if (!Key_valid(request.headers['x-addon-key'])) return Send(response, 403, { error: 'auth' });
        const proxy = request.url.match(/^\/run\/([a-z0-9_-]+)(\/.*)$/);
        if (proxy) return Proxy(request, response, proxy[1], proxy[2]);

        if (request.method === 'GET' && request.url === '/list') {
            return Send(response, 200, { addons: Object.keys(addon_list).map(Describe_addon), installs: [...install_list.values()] });
        }
        if (request.method !== 'POST') return Send(response, 404, { error: 'not exist' });

        const body = await Read_body(request);
        if (request.url === '/install') {
            const url = String(body.url || '').trim().replace(/\/+$/, '');
            if (!Url_valid(url)) throw new Addon_error('invalid data');
            if (Object.values(addon_list).some(addon => addon.url === url)) throw new Addon_error('exist');
            if (install_list.get(url)?.status !== 'busy') {
                install_list.set(url, { url, status: 'busy' });
                Install_addon(url);
            }
            return Send(response, 200, {});
        }
        if (request.url === '/dismiss') {
            if (install_list.get(body.url)?.status === 'failed') install_list.delete(body.url);
            return Send(response, 200, {});
        }
        const action = request.url.match(/^\/addon\/([a-z0-9_-]+)\/([a-z]+)$/);
        if (!action) return Send(response, 404, { error: 'not exist' });
        await Act_addon(action[1], action[2], body);
        Send(response, 200, {});
    } catch (error) {
        if (!(error instanceof Addon_error)) console.error(error.message);
        if (!response.headersSent) Send(response, 400, { error: error instanceof Addon_error ? error.message : 'error' });
    }
}).listen(Number(process.env.ADDON_PORT) || 3930, () => {
    for (const entry of fs.readdirSync(root)) {
        if (entry.startsWith('install-')) fs.rmSync(path.join(root, entry), { recursive: true, force: true });
    }
    for (const name of Object.keys(addon_list)) Start_addon(name);
    console.log('addon runner ready');
});

async function Shut_down() {
    await Promise.all([...run_list.keys()].map(Stop_addon));
    process.exit(0);
}
process.on('SIGTERM', Shut_down);
process.on('SIGINT', Shut_down);
