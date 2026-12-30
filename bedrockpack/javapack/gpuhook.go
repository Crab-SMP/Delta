package javapack

// gpuShaderHook is what the conversion calls when a pack has the GPU menus' fonts.
// (Its one declaration belongs beside the call: drop this file where that is already there.)
var gpuShaderHook func(b *builder)
