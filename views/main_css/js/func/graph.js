"use strict";

let graph_request = 0;

const graph_position = (svg) => new Map([...svg.querySelectorAll('a')].map((link) => [
    link.querySelector('title').textContent, [Number(link.dataset.now_x || link.dataset.x), Number(link.dataset.now_y || link.dataset.y)]
]));

const graph_load = async (url, push, from) => {
    const request = ++graph_request;
    let page = null;
    try {
        const response = await fetch(url);
        page = new DOMParser().parseFromString(await response.text(), 'text/html');
    } catch {}
    if(request !== graph_request) {
        return;
    }
    const next = page && page.querySelector('.opennamu_graph');
    const now = document.querySelector('.opennamu_graph');
    if(!next || !now) {
        location.href = url;
        return;
    }
    const svg = [...now.querySelectorAll('svg')].find((item) => item.getBoundingClientRect().width > 0);
    const position_map = svg ? graph_position(svg) : new Map();
    if(push) {
        history.pushState(null, '', url);
    }
    document.title = page.title;
    now.replaceWith(next);
    for(const item of next.querySelectorAll('.opennamu_graph_view svg')) {
        graph_start(item, position_map, position_map.get(from));
    }
};

const graph_start = (svg, position_map, origin) => {
    const full = svg.viewBox.baseVal;
    const [left, top, width, height] = [full.x, full.y, full.width, full.height];
    const pointer_map = new Map();
    let scale = 1;
    let x = left;
    let y = top;
    let moved = false;
    let hold = null;
    let frame = 0;
    let opening = position_map.size > 0;

    const node_list = [...svg.querySelectorAll('a')].map((link) => {
        const home_x = Number(link.dataset.x);
        const home_y = Number(link.dataset.y);
        const [start_x, start_y] = position_map.get(link.querySelector('title').textContent) || origin || [home_x, home_y];
        return { link, home_x, home_y, base_x: home_x, base_y: home_y, x: start_x, y: start_y, move_x: 0, move_y: 0, fixed: false, radius: Number(link.dataset.radius) };
    });
    const line_list = [...svg.querySelectorAll('line')].map((line) => {
        const from = node_list[line.dataset.from];
        const to = node_list[line.dataset.to];
        return { line, from, to, size: Math.hypot(from.home_x - to.home_x, from.home_y - to.home_y) };
    });

    const place = () => {
        for(const node of node_list) {
            node.x = Math.min(Math.max(node.x, left + node.radius), left + width - node.radius);
            node.y = Math.min(Math.max(node.y, top + node.radius), top + height - node.radius - 20);
            node.link.dataset.now_x = node.x;
            node.link.dataset.now_y = node.y;
            node.link.setAttribute('transform', 'translate(' + (node.x - node.base_x) + ' ' + (node.y - node.base_y) + ')');
        }
        for(const { line, from, to } of line_list) {
            line.setAttribute('x1', from.x);
            line.setAttribute('y1', from.y);
            line.setAttribute('x2', to.x);
            line.setAttribute('y2', to.y);
        }
    };
    const step = () => {
        if(opening && !hold) {
            let rest = 0;
            for(const node of node_list) {
                node.x += (node.home_x - node.x) * 0.16;
                node.y += (node.home_y - node.y) * 0.16;
                rest = Math.max(rest, Math.hypot(node.home_x - node.x, node.home_y - node.y));
            }
            opening = rest > 0.5;
            place();
            frame = requestAnimationFrame(step);
            return;
        }
        opening = false;
        for(const node of node_list) {
            node.move_x = (node.move_x + (node.home_x - node.x) * 0.02) * 0.8;
            node.move_y = (node.move_y + (node.home_y - node.y) * 0.02) * 0.8;
        }
        for(const { from, to, size } of line_list) {
            const gap_x = to.x - from.x;
            const gap_y = to.y - from.y;
            const distance = Math.hypot(gap_x, gap_y) + 0.01;
            const force = (distance - size) * 0.02 / distance;
            from.move_x += gap_x * force;
            from.move_y += gap_y * force;
            to.move_x -= gap_x * force;
            to.move_y -= gap_y * force;
        }
        for(let index = 0; index < node_list.length; index++) {
            for(let other = 0; other < index; other++) {
                const first = node_list[index];
                const second = node_list[other];
                const gap_x = first.x - second.x || 0.1;
                const gap_y = first.y - second.y;
                const distance = Math.hypot(gap_x, gap_y);
                const over = first.radius + second.radius + 16 - distance;
                if(over > 0) {
                    const force = over * 0.08 / distance;
                    first.move_x += gap_x * force;
                    first.move_y += gap_y * force;
                    second.move_x -= gap_x * force;
                    second.move_y -= gap_y * force;
                }
            }
        }
        let speed = 0;
        for(const node of node_list) {
            if(node.fixed) {
                node.move_x = 0;
                node.move_y = 0;
                continue;
            }
            node.x += node.move_x;
            node.y += node.move_y;
            speed = Math.max(speed, Math.hypot(node.move_x, node.move_y));
        }
        place();
        frame = hold || speed > 0.05 ? requestAnimationFrame(step) : 0;
    };
    const wake = () => {
        if(!frame) {
            frame = requestAnimationFrame(step);
        }
    };

    const draw = () => {
        x = Math.min(Math.max(x, left), left + width - width / scale);
        y = Math.min(Math.max(y, top), top + height - height / scale);
        svg.setAttribute('viewBox', [x, y, width / scale, height / scale].join(' '));
        svg.classList.toggle('opennamu_graph_zoom', scale > 1);
    };
    const zoom = (next, client_x, client_y) => {
        const rect = svg.getBoundingClientRect();
        const rate_x = (client_x - rect.left) / rect.width;
        const rate_y = (client_y - rect.top) / rect.height;
        next = Math.min(Math.max(next, 1), 6);
        x += rate_x * width * (1 / scale - 1 / next);
        y += rate_y * height * (1 / scale - 1 / next);
        scale = next;
        draw();
    };
    const pan = (move_x, move_y) => {
        const rate = width / scale / svg.getBoundingClientRect().width;
        x -= move_x * rate;
        y -= move_y * rate;
        draw();
    };
    const gesture = () => {
        const [first, second] = [...pointer_map.values()];
        return {
            x: (first.x + second.x) / 2,
            y: (first.y + second.y) / 2,
            size: Math.max(Math.hypot(first.x - second.x, first.y - second.y), 1)
        };
    };

    svg.addEventListener('wheel', (event) => {
        if(scale === 1 && event.deltaY > 0) {
            return;
        }
        event.preventDefault();
        const delta = event.deltaMode === 1 ? event.deltaY * 33 : event.deltaY;
        zoom(scale * Math.exp(-Math.min(Math.max(delta, -200), 200) * 0.002), event.clientX, event.clientY);
    }, { passive: false });

    svg.addEventListener('touchstart', (event) => {
        if(event.touches.length > 1) {
            event.preventDefault();
        }
    }, { passive: false });
    svg.addEventListener('touchmove', (event) => {
        if(hold) {
            event.preventDefault();
        }
    }, { passive: false });

    svg.addEventListener('pointerdown', (event) => {
        if(event.button !== 0) {
            return;
        }
        if(pointer_map.size === 0) {
            moved = false;
            const link = event.target.closest('a');
            hold = node_list.find((node) => node.link === link) || null;
        } else {
            hold = null;
        }
        pointer_map.set(event.pointerId, { x: event.clientX, y: event.clientY });
    });
    svg.addEventListener('pointermove', (event) => {
        const last = pointer_map.get(event.pointerId);
        if(!last) {
            return;
        }
        const next = { x: event.clientX, y: event.clientY };
        if(!moved && pointer_map.size === 1 && Math.hypot(next.x - last.x, next.y - last.y) < 5) {
            return;
        }
        if(!moved) {
            moved = true;
            for(const id of pointer_map.keys()) {
                svg.setPointerCapture(id);
            }
        }
        if(pointer_map.size === 2) {
            const before = gesture();
            pointer_map.set(event.pointerId, next);
            const after = gesture();
            pan(after.x - before.x, after.y - before.y);
            zoom(scale * after.size / before.size, after.x, after.y);
            return;
        }
        pointer_map.set(event.pointerId, next);
        if(pointer_map.size === 1 && hold) {
            const rate = width / scale / svg.getBoundingClientRect().width;
            hold.x += (next.x - last.x) * rate;
            hold.y += (next.y - last.y) * rate;
            hold.home_x = hold.x;
            hold.home_y = hold.y;
            hold.fixed = true;
            wake();
        } else if(pointer_map.size === 1) {
            pan(next.x - last.x, next.y - last.y);
        }
    });
    for(const name of ['pointerup', 'pointercancel', 'pointerleave']) {
        svg.addEventListener(name, (event) => {
            pointer_map.delete(event.pointerId);
            hold = null;
        });
    }

    for(const button of document.querySelectorAll('.opennamu_graph_button button')) {
        button.addEventListener('click', () => {
            const rect = svg.getBoundingClientRect();
            if(rect.width === 0) {
                return;
            }
            const show_top = Math.max(rect.top, 0);
            const show_bottom = Math.min(rect.bottom, window.innerHeight);
            zoom(scale * Number(button.value), rect.left + rect.width / 2, (show_top + show_bottom) / 2);
        });
    }

    svg.addEventListener('dragstart', (event) => event.preventDefault());
    svg.addEventListener('click', (event) => {
        if(moved) {
            event.preventDefault();
            return;
        }
        const link = event.target.closest('a');
        const url = link ? link.getAttribute('href') : '';
        if(url.startsWith('/search_graph?') && !event.ctrlKey && !event.metaKey && !event.shiftKey) {
            event.preventDefault();
            graph_load(url, true, link.querySelector('title').textContent);
        }
    }, true);

    if(position_map.size > 0) {
        place();
        wake();
    }
};

for(const svg of document.querySelectorAll('.opennamu_graph_view svg')) {
    graph_start(svg, new Map());
}
window.addEventListener('popstate', () => graph_load(location.href, false));
