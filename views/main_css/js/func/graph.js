"use strict";

const graph_view = document.querySelector('.opennamu_graph_view');
let graph_panel_count = 0;

graph_view.addEventListener('click', (event) => {
    if(event.target.closest('.opennamu_graph_panel button')) {
        event.target.closest('.opennamu_graph_panel').remove();
    }
});

for(const svg of document.querySelectorAll('.opennamu_graph_view svg')) {
    const full = svg.viewBox.baseVal;
    let [left, top, width, height] = [full.x, full.y, full.width, full.height];
    let bound = [left, top, width, height];
    const [full_left, full_width] = [left, width];
    const pointer_map = new Map();
    let scale = 1;
    let x = left;
    let y = top;
    let moved = false;
    let hold = null;
    let frame = 0;
    let opening = false;
    let add_count = 0;

    const make_node = (link, x, y) => {
        const base_x = Number(link.dataset.x);
        const base_y = Number(link.dataset.y);
        x = x ?? base_x;
        y = y ?? base_y;
        return { link, name: link.dataset.name, base_x, base_y, home_x: x, home_y: y, x, y, move_x: 0, move_y: 0, fixed: false, radius: Number(link.dataset.radius) };
    };
    const drop_node = (node) => {
        node.link.remove();
        node_list.splice(node_list.indexOf(node), 1);
        for(const item of line_list.filter(({ from, to }) => from === node || to === node)) {
            item.line.remove();
            line_list.splice(line_list.indexOf(item), 1);
        }
    };
    const make_line = (line, from, to) => ({ line, from, to, size: Math.hypot(from.home_x - to.home_x, from.home_y - to.home_y) });
    const node_list = [...svg.querySelectorAll('a')].map((link) => make_node(link));
    const line_list = [...svg.querySelectorAll('line')].map((line) => make_line(line, node_list[line.dataset.from], node_list[line.dataset.to]));

    const node_limit = Math.max(node_list.length, svg.classList.contains('opennamu_graph_wide') ? 60 : 40);

    const place = () => {
        for(const node of node_list) {
            if(!opening) {
                node.x = Math.min(Math.max(node.x, left + node.radius), left + width - node.radius);
                node.y = Math.min(Math.max(node.y, top + node.radius), top + height - node.radius - 20);
            }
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
            [left, top, width, height] = [left, top, width, height].map((value, index) => value + (bound[index] - value) * 0.16);
            opening = rest > 0.5 || Math.abs(bound[2] - width) > 0.5 || Math.abs(bound[3] - height) > 0.5;
            draw();
            place();
            frame = requestAnimationFrame(step);
            return;
        }
        opening = false;
        [left, top, width, height] = bound;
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

    const arrange = () => {
        const count = 300;
        const is_wide = svg.classList.contains('opennamu_graph_wide');
        const position_list = node_list.map((node) => ({ node, x: node.home_x, y: node.home_y, move_x: 0, move_y: 0 }));
        const position_map = new Map(position_list.map((item) => [item.node, item]));
        const split = () => {
            let over = false;
            for(let index = 0; index < position_list.length; index++) {
                for(let other = 0; other < index; other++) {
                    const first = position_list[index];
                    const second = position_list[other];
                    const extra = Math.max(first.node.radius + second.node.radius - 52, 0);
                    const over_x = 116 + extra - Math.abs(first.x - second.x);
                    const over_y = 96 + extra - Math.abs(first.y - second.y);
                    if(over_x <= 0.5 || over_y <= 0.5) {
                        continue;
                    }
                    over = true;
                    const key = over_x < (is_wide ? over_y : 24) ? 'x' : 'y';
                    const shift = (key === 'x' ? over_x : over_y) * (first[key] < second[key] ? -0.3 : 0.3);
                    first[key] += first.node.fixed ? 0 : shift;
                    second[key] -= second.node.fixed ? 0 : shift;
                }
            }
            for(const item of is_wide ? [] : position_list) {
                item.x = Math.min(Math.max(item.x, full_left + 60), full_left + full_width - 60);
            }
            return over;
        };
        for(let turn = 0; turn < count; turn++) {
            for(const item of position_list) {
                item.move_x = (item.node.home_x - item.x) * 0.02;
                item.move_y = (item.node.home_y - item.y) * 0.03;
            }
            for(let index = 0; index < position_list.length; index++) {
                for(let other = 0; other < index; other++) {
                    const first = position_list[index];
                    const second = position_list[other];
                    const gap_x = first.x - second.x;
                    const gap_y = first.y - second.y;
                    const distance = Math.hypot(gap_x, gap_y) + 0.01;
                    if(distance < 420) {
                        const force = Math.min(260000 / (distance * distance), 60) * 0.35 / distance;
                        first.move_x += gap_x * force;
                        first.move_y += gap_y * force;
                        second.move_x -= gap_x * force;
                        second.move_y -= gap_y * force;
                    }
                }
            }
            for(const line of line_list) {
                const from = position_map.get(line.from);
                const to = position_map.get(line.to);
                const gap_x = from.x - to.x;
                const gap_y = from.y - to.y;
                const distance = Math.hypot(gap_x, gap_y) + 0.01;
                const force = (distance - 150) * 0.2 / distance;
                from.move_x -= gap_x * force;
                from.move_y -= gap_y * force;
                to.move_x += gap_x * force;
                to.move_y += gap_y * force;
            }
            const limit = 14 * (1 - turn / count) + 0.4;
            for(const item of position_list) {
                if(!item.node.fixed) {
                    const size = Math.hypot(item.move_x, item.move_y) + 0.01;
                    item.x += item.move_x * Math.min(size, limit) / size;
                    item.y += item.move_y * Math.min(size, limit) / size;
                }
            }
            if(turn > count / 2) {
                split();
            }
        }
        for(let turn = 0; turn < 200 && split(); turn++) {}
        for(const { node, x, y } of position_list) {
            node.home_x = x;
            node.home_y = y;
        }
        for(const line of line_list) {
            line.size = Math.hypot(line.from.home_x - line.to.home_x, line.from.home_y - line.to.home_y);
        }
        const start_x = Math.min(...node_list.map((node) => node.home_x - node.radius - 50));
        const start_y = Math.min(...node_list.map((node) => node.home_y - node.radius - 20));
        const size_x = Math.max(...node_list.map((node) => node.home_x + node.radius + 50)) - start_x;
        const size_y = Math.max(...node_list.map((node) => node.home_y + node.radius + 40)) - start_y;
        const wide = is_wide ? Math.max(size_x, size_y * 1.55) : size_x;
        bound = [start_x - (wide - size_x) / 2, start_y, wide, size_y];
        svg.style.setProperty('--graph_width', Math.max(wide, 1360) + 'px');
    };
    const add = async (link) => {
        if(link.classList.contains('opennamu_graph_wait')) {
            return;
        }
        link.classList.add('opennamu_graph_wait');
        const panel_number = ++graph_panel_count;
        const url = link.getAttribute('href');
        let next = null;
        let panel = null;
        try {
            const response = await fetch(url);
            const page = new DOMParser().parseFromString(await response.text(), 'text/html');
            next = page.querySelector('.opennamu_graph_view svg.' + svg.classList[0]);
            panel = page.querySelector('.opennamu_graph_panel');
        } catch {}
        link.classList.remove('opennamu_graph_wait');
        const center = node_list.find((node) => node.link === link);
        const link_list = next ? [...next.querySelectorAll('a')] : [];
        const next_center = link_list.find((item) => item.dataset.name === center.name);
        if(!next_center) {
            location.href = url;
            return;
        }
        if(panel && panel_number === graph_panel_count) {
            graph_view.querySelector('.opennamu_graph_panel')?.remove();
            graph_view.prepend(document.importNode(panel, true));
        }
        link.setAttribute('href', link.dataset.url);

        const is_category = (name) => name.startsWith('category:');
        const color_of = (item) => (item.querySelector('rect') || item).getAttribute('class')?.match(/color_(\d)/)?.[1];
        const name_map = new Map(node_list.map((node) => [node.name, node]));
        const edge_list = [...next.querySelectorAll('line')].map((line) => ({ line, from: link_list[line.dataset.from].dataset.name, to: link_list[line.dataset.to].dataset.name }))
            .filter(({ from, to }) => from === center.name || !name_map.has(to) || (!is_category(from) && !name_map.has(from)));
        const add_list = link_list.filter(({ dataset: { name } }) => !name_map.has(name) && edge_list.some(({ from, to }) => from === name || to === name));
        const color_map = new Map();
        let color_count = node_list.filter((node) => is_category(node.name)).length;
        for(const item of link_list.filter((item) => is_category(item.dataset.name))) {
            const old = name_map.get(item.dataset.name);
            color_map.set(color_of(item), old ? color_of(old.link) : String(color_count++ % 8));
        }
        const paint = (element) => {
            for(const item of [element, ...element.querySelectorAll('[class]')]) {
                const name = item.getAttribute('class');
                if(name) {
                    item.setAttribute('class', name.replace(/color_(\d)/, (all, color) => 'color_' + (color_map.get(color) ?? color)));
                }
            }
        };

        const first_link = svg.querySelector('a');
        add_list.forEach((item, index) => {
            const element = document.importNode(item, true);
            const clip = element.querySelector('clipPath');
            if(clip) {
                clip.id += '_' + ++add_count;
                element.querySelector('image').setAttribute('clip-path', 'url(#' + clip.id + ')');
            }
            paint(element);
            svg.append(element);
            const angle = Math.PI * 2 * index / add_list.length;
            const node = make_node(element, center.x + Math.cos(angle) * 60, center.y + Math.sin(angle) * 60);
            node_list.push(node);
            name_map.set(node.name, node);
        });
        for(const { line, from, to } of edge_list) {
            const first = name_map.get(from);
            const second = name_map.get(to);
            if(line_list.some((item) => (item.from === first && item.to === second) || (item.from === second && item.to === first))) {
                continue;
            }
            const element = document.importNode(line, true);
            paint(element);
            svg.insertBefore(element, first_link);
            line_list.push(make_line(element, first, second));
        }
        const keep_set = new Set(link_list.map((item) => item.dataset.name));
        const far_list = node_list.filter((node) => !keep_set.has(node.name))
            .sort((first, second) => Math.hypot(second.x - center.x, second.y - center.y) - Math.hypot(first.x - center.x, first.y - center.y));
        for(const node of far_list) {
            if(node_list.length <= node_limit) {
                break;
            }
            drop_node(node);
        }
        for(const node of node_list.filter((node) => is_category(node.name) && !line_list.some(({ from, to }) => from === node || to === node))) {
            drop_node(node);
        }
        if(add_list.length === 0) {
            place();
            return;
        }
        arrange();
        opening = true;
        wake();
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
        if(event.target.closest('.opennamu_graph_name')) {
            event.preventDefault();
            window.open(link.dataset.url, event.ctrlKey || event.metaKey || event.shiftKey ? '_blank' : '_self');
            return;
        }
        if(url.startsWith('/search_graph?') && !event.ctrlKey && !event.metaKey && !event.shiftKey) {
            event.preventDefault();
            add(link);
        }
    }, true);
}
