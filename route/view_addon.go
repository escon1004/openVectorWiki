package route

import (
	"opennamu/route/tool"
)

func View_addon(config tool.Config, name string) string {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	link := tool.Addon_path + name
	title := ""
	if list, err := tool.Addon_list_load(); err == nil {
		for _, addon := range list.Addons {
			if addon.Name == name {
				title = addon.Title
			}
		}
	}
	if title == "" {
		return ""
	}

	data := `<iframe class="opennamu_addon_frame" title="` + tool.HTML_escape(title) + `"></iframe>` +
		`<script>(() => {
			const frame = document.querySelector(".opennamu_addon_frame");
			const form = [...document.querySelectorAll('form[action="/search"]:has([name="search"])')].find(form => form.offsetWidth);
			const input = form?.querySelector('[name="search"]');
			const query = submit => {
				const box = form.getBoundingClientRect(), view = frame.getBoundingClientRect();
				frame.contentWindow.postMessage({ addon_query: input.value, left: box.left - view.left, width: box.width, submit }, "*");
			};
			const connect = placeholder => {
				input.placeholder = placeholder;
				input.setAttribute("aria-label", placeholder);
				if(!form.dataset.addon) {
					form.dataset.addon = "1";
					input.addEventListener("input", () => query(false));
					input.addEventListener("focus", () => query(false));
					form.addEventListener("submit", event => {
						event.preventDefault();
						query(true);
						input.blur();
					});
				}
				query(false);
			};
			frame.src = "` + link + `/" + location.hash;
			addEventListener("message", event => {
				if(event.source !== frame.contentWindow) {
					return;
				}
				const hash = event.data?.addon_hash, search = event.data?.addon_search;
				if(typeof hash === "string" && (hash === "" || hash.startsWith("#"))) {
					history.replaceState(null, "", location.pathname + hash);
				}
				if(input && typeof search === "string") {
					connect(search);
				}
				if(input && event.data?.addon_search_clear) {
					input.value = "";
				}
			});
		})();</script>`

	return tool.Get_template(db, config, title, data, []any{}, [][]any{}, map[string]string{})
}
