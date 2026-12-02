// Only the landing template loads this script. The JSON travels with the page.
function renderRoadmap(section) {
  const config = JSON.parse(section.dataset.roadmap);
  if (config.enabled !== true || !Array.isArray(config.milestones)) return;
  const route = section.querySelector(".roadmap-route");
  const template = section.querySelector("template");
  for (const stop of config.milestones) {
    if (!stop || stop.done === true || typeof stop.title !== "string" || !stop.title.trim()) continue;
    const item = template.content.cloneNode(true);
    item.querySelector(".milestone-label").textContent = stop.label || "";
    item.querySelector("h3").textContent = stop.title;
    item.querySelector("p").textContent = stop.description || "";
    route.append(item);
  }
  section.hidden = route.childElementCount === 0;
}
document.querySelectorAll("[data-roadmap]").forEach(renderRoadmap);
