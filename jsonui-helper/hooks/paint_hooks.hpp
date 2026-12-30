// The calls perlin-jsonui's rasterizer and text layout make with patches/paint-list.patch applied.
// While a recording is active the rasterizer's primitives list their calls here instead of
// painting, so the list is what Perlin's own code would paint. Everything that can live outside
// their files is here; the patch only holds the call sites.
#pragma once

#include <jsonui/assets.hpp>
#include <jsonui/frame.hpp>
#include <jsonui/image.hpp>
#include <jsonui/text.hpp>

#include <algorithm>
#include <cmath>
#include <cstddef>
#include <cstdint>
#include <memory>
#include <string>
#include <string_view>
#include <vector>

namespace delta_paint {

// Target pixels: x0 <= x < x1, y0 <= y < y1.
struct box {
    int x0 = 0, y0 = 0, x1 = 0, y1 = 0;

    bool empty() const {
        return x1 <= x0 || y1 <= y0;
    }

    bool covers(const box& o) const {
        return o.x0 >= x0 && o.y0 >= y0 && o.x1 <= x1 && o.y1 <= y1;
    }
};

struct colour {
    float r = 1, g = 1, b = 1, a = 1;
};

// The bits of a glyph's flags in the reply.
inline constexpr std::uint8_t bold = 1, italic = 2, unicode_page = 4, icon = 8, obfuscated = 16;

// What a text layout knows of a glyph quad beyond where it lies.
struct letter {
    char32_t code = 0; // the text's own character, after emoticons and font remapping
    std::uint8_t flags = 0;
    bool second = false; // the second copy of a bold glyph
    float shadow = 0;    // a shadow copy: how far it lies from its glyph, in GUI units
};

enum class kind : std::uint8_t { picture, fill, gradient };

struct op {
    kind what = kind::fill;
    std::size_t control = 0; // into frame::controls
    box dst, clip;           // dst before the clip
    jsonui::rect src;        // texels; a negative span flips
    colour color, color2;    // tint or fill; gradient: the two ends
    float opacity = 1;       // gradient: the control's alpha, on top of both ends
    bool horizontal = false, bilinear = false, grayscale = false;
    int mode = 0;    // the canvas's sample mode
    float shear = 0; // italic: how far the top row is pushed right, as the canvas takes it
    // What was sampled, for telling the picture; it may be gone after the frame.
    const jsonui::image* image = nullptr;
    int source = -1;   // into recording::sources: a control's own picture
    bool text = false; // a label's glyph
    letter glyph;
};

// A picture an image control asked for: only its size is needed, so its pixels are not read.
struct source {
    std::string ref, file_system;
    std::shared_ptr<const jsonui::image> picture;
};

struct recording {
    std::vector<op> ops;
    std::vector<source> sources;
    std::vector<letter> letters; // of the last text layout, by quad
    std::size_t control = 0;
    std::size_t next_letter = SIZE_MAX; // of the textured() call that follows
    bool all = false;                   // the canvas edges cut nothing
};

inline thread_local recording* active = nullptr;

// ---- Raster.cpp ----

template <class Box> Box bounds(Box canvas) {
    if (active && active->all)
        return {-(1 << 24), -(1 << 24), 1 << 24, 1 << 24};
    return canvas;
}

inline void control(std::size_t index) {
    if (active) {
        active->control = index;
        active->next_letter = SIZE_MAX;
    }
}

inline std::shared_ptr<const jsonui::image> pixels(const jsonui::assets& resources, std::string_view ref,
                                                   std::string_view file_system,
                                                   const jsonui::texture_asset& texture) {
    if (!active)
        return resources.pixels(ref, file_system);
    std::shared_ptr<const jsonui::image> picture;
    if (texture.width > 0 && texture.height > 0) {
        auto sized = std::make_shared<jsonui::image>();
        sized->width = texture.width;
        sized->height = texture.height;
        picture = std::move(sized);
    } else
        picture = resources.pixels(ref, file_system); // a header that does not tell the size
    if (picture)
        active->sources.push_back({std::string(ref), std::string(file_system), picture});
    return picture;
}

// The quad a label draws next.
inline void glyph(std::ptrdiff_t quad) {
    if (active)
        active->next_letter = static_cast<std::size_t>(quad);
}

template <class Box, class Colour>
bool gradient(const Box& full, const Box& clip, const Colour& from, const Colour& to, bool horizontal,
              float opacity) {
    if (!active)
        return false;
    const box dst{full.x0, full.y0, full.x1, full.y1}, cut{clip.x0, clip.y0, clip.x1, clip.y1};
    if (std::max(dst.x0, cut.x0) >= std::min(dst.x1, cut.x1) ||
        std::max(dst.y0, cut.y0) >= std::min(dst.y1, cut.y1))
        return true;
    op o;
    o.what = kind::gradient;
    o.control = active->control;
    o.dst = dst;
    o.clip = cut;
    o.color = {from.r, from.g, from.b, from.a};
    o.color2 = {to.r, to.g, to.b, to.a};
    o.horizontal = horizontal;
    o.opacity = opacity;
    active->ops.push_back(o);
    return true;
}

// ---- Canvas.hpp ----

template <class Box, class Colour> void fill(const Box& area, const Box& clip, const Colour& c) {
    op o;
    o.control = active->control;
    o.dst = {area.x0, area.y0, area.x1, area.y1};
    o.clip = {clip.x0, clip.y0, clip.x1, clip.y1};
    o.color = {c.r, c.g, c.b, c.a};
    active->ops.push_back(o);
}

template <class Box, class Colour, class Mode>
void textured(const Box& snapped, const jsonui::rect& dst, const jsonui::rect& src, const jsonui::image& tex,
              const Box& clip, const Colour& tint, bool bilinear, bool grayscale, Mode mode, float shear,
              float gs) {
    const std::size_t next = active->next_letter;
    active->next_letter = SIZE_MAX;
    // The canvas's own tests for a call that touches no pixel.
    if (dst.width <= 0 || dst.height <= 0 || tint.a <= 0 || snapped.x1 <= snapped.x0 ||
        snapped.y1 <= snapped.y0)
        return;
    const int reach = shear != 0 ? static_cast<int>(std::ceil(std::fabs(shear) * gs)) : 0;
    if (std::max(snapped.x0, clip.x0) >= std::min(snapped.x1 + reach, clip.x1) ||
        std::max(snapped.y0, clip.y0) >= std::min(snapped.y1, clip.y1))
        return;
    op o;
    o.what = kind::picture;
    o.control = active->control;
    o.dst = {snapped.x0, snapped.y0, snapped.x1, snapped.y1};
    o.clip = {clip.x0, clip.y0, clip.x1, clip.y1};
    o.src = src;
    o.color = {tint.r, tint.g, tint.b, tint.a};
    o.bilinear = bilinear;
    o.grayscale = grayscale;
    o.mode = static_cast<int>(mode);
    o.shear = shear * gs;
    o.image = &tex;
    for (auto i = active->sources.size(); i-- > 0;)
        if (active->sources[i].picture.get() == &tex) {
            o.source = static_cast<int>(i);
            break;
        }
    if (next < active->letters.size()) {
        o.text = true;
        o.glyph = active->letters[next];
    }
    active->ops.push_back(o);
}

// ---- Fonts.cpp ----

// A quad a text layout is about to add as its quad-th.
template <class Letter, class Face>
void glyph_laid(std::size_t quad, const Letter& l, const Face& g, bool random, float shadow, bool second) {
    if (!active)
        return;
    if (active->letters.size() <= quad)
        active->letters.resize(quad + 1);
    auto& out = active->letters[quad];
    out.code = l.code;
    out.flags = static_cast<std::uint8_t>(
        (l.format.bold ? bold : 0) | (l.format.italic ? italic : 0) |
        (g.kind == jsonui::glyph_kind::bitmap && !g.ascii ? unicode_page : 0) | (g.icon ? icon : 0) |
        (random ? obfuscated : 0));
    out.second = second;
    out.shadow = shadow;
}

}
