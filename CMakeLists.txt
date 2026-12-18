# CMake 3.30 required for FetchContent performance improvements (CMP0168)
cmake_minimum_required(VERSION 3.30)

string( TIMESTAMP YEAR "%y" ) # e.g., "25"
string( TIMESTAMP DOY "%j" ) # e.g., "192"
string( TIMESTAMP PROJECT_YEAR "%Y" )
math( EXPR BUILD_NUM "${YEAR}%100 * 1000 + ${DOY}" )

set( PROJECT_VERSION_MAJOR 0 )
set( PROJECT_VERSION_MINOR 1 )
set( PROJECT_VERSION_PATCH 0 )
set( PROJECT_VERSION_BUILD ${BUILD_NUM} )
set( PROJECT_VERSION_YEAR ${PROJECT_YEAR} )

project( kwxGO
    LANGUAGES C CXX
    VERSION ${PROJECT_VERSION_MAJOR}.${PROJECT_VERSION_MINOR}.${PROJECT_VERSION_PATCH}.${PROJECT_VERSION_BUILD}
    DESCRIPTION "kwxGO - Go bindings for wxWidgets via kwxFFI"
    HOMEPAGE_URL "https://github.com/KeyWorksRW/kwxGO" )

# ###################### sccache #######################
find_program(SCCACHE_PROGRAM sccache)
if(SCCACHE_PROGRAM)
    message(STATUS "sccache found: ${SCCACHE_PROGRAM}")
    set(CMAKE_C_COMPILER_LAUNCHER "${SCCACHE_PROGRAM}")
    set(CMAKE_CXX_COMPILER_LAUNCHER "${SCCACHE_PROGRAM}")
else()
    message(STATUS "sccache not found; building without a compiler cache")
endif()

# ###################### Compiler Guard #######################
# CGo requires GCC or Clang with MinGW-w64 ABI on Windows.
# MSVC (cl.exe) produces incompatible object format and C++ ABI.
if( MSVC )
    message( FATAL_ERROR
        "MSVC (cl.exe) is not supported. kwxGO requires GCC or Clang targeting the "
        "MinGW-w64 ABI for CGo compatibility. "
        "Use the 'ninja-gcc' or 'ninja-clang' CMake preset." )
endif()

# ###################### General Settings #######################
# kwxFFI's public headers (kwx_wrapper.h) require C++23 (std::bit_cast and
# friends), so kwxGO's own C++ sources must use the same standard.
set( CMAKE_CXX_STANDARD 23 )
set( CMAKE_CXX_STANDARD_REQUIRED True )
set( CMAKE_CXX_EXTENSIONS OFF )

# ###################### Options #######################

# kwxFFI and wxWidgets are always Release — no debug CRT needed.
# Go debugging (Delve + -gcflags) is independent of C/C++ debug info.
set(CMAKE_BUILD_TYPE Release CACHE STRING "Always Release for C/C++ code." FORCE)

# Only generate compile_commands.json for local development
if ( NOT DEFINED ENV{CI} )
    # creates a compile_commands.json file in the build directory, suitable for clangd
    set( CMAKE_EXPORT_COMPILE_COMMANDS ON )
endif()

# Use the published prebuilt kwxFFI + wxWidgets bundle instead of fetching and
# compiling them from source. Set to OFF to build from source, or to the path
# of an already-extracted bundle to skip the download. No bundle is published
# for macOS or Linux, so the default is ON only on Windows.
if( WIN32 )
    option(KWXFFI_USE_PREBUILT "Use the prebuilt kwxFFI + wxWidgets bundle" ON)
else()
    option(KWXFFI_USE_PREBUILT "Use the prebuilt kwxFFI + wxWidgets bundle" OFF)
endif()

# ###################### ccache support #######################
find_program( CCACHE_PROGRAM ccache )

if( CCACHE_PROGRAM )
    message( STATUS "Using ccache: ${CCACHE_PROGRAM}" )
    set( CMAKE_C_COMPILER_LAUNCHER "${CCACHE_PROGRAM}" )
    set( CMAKE_CXX_COMPILER_LAUNCHER "${CCACHE_PROGRAM}" )

    message( NOTICE "ccache detected. Configure ccache globally for your development environment:" )
    message( NOTICE "  Recommended for all platforms:" )
    message( NOTICE "    ccache --set-config=compression=true" )
    message( NOTICE "    ccache --set-config=max_size=<appropriate for your projects>" )
    message( NOTICE "    ccache --set-config=sloppiness=pch_defines,time_macros,include_file_mtime,include_file_ctime" )

    if( MSVC )
        message( NOTICE "  Required for MSVC:" )

        message( NOTICE "    ccache --set-config=pch_external_checksum=true" )
        message( NOTICE "    ccache --set-config=depend_mode=true" )
        message( NOTICE "    ccache --set-config=\"ignore_options=/Zi /Z7 /ZI /FS /Fd*\"" )
    endif()

    message( NOTICE "  Run 'ccache --show-config' to verify current settings" )
    message( NOTICE "  Run 'ccache -s' to monitor cache usage" )
endif()

# ###################### kwxFFI/wxWidgets via FetchContent #######################

include( FetchContent )

# Suppress verbose FetchContent git output (CMake 3.30+)
set(FETCHCONTENT_QUIET ON)

#-----------------------------------------------------------------------------
# Download the prebuilt bundle for this toolchain lane when KWXFFI_USE_PREBUILT
# is the boolean ON (the default on Windows) rather than a path to an extracted
# bundle. kwxGO rejects MSVC, so the Windows lane is win-clang; the clang-cl
# simulation test is kept so the lane matches the publisher's test.
#-----------------------------------------------------------------------------
if(KWXFFI_USE_PREBUILT MATCHES "^([Oo][Nn]|[Tt][Rr][Uu][Ee]|[Yy][Ee][Ss]|1)$")
    if(MSVC OR CMAKE_CXX_SIMULATE_ID STREQUAL "MSVC")
        set(kwxffi_prebuilt_lane win-msvc)
    else()
        set(kwxffi_prebuilt_lane win-clang)
    endif()
    message(STATUS "Downloading prebuilt kwxFFI bundle (${kwxffi_prebuilt_lane}) ...")
    FetchContent_Declare(kwxffi_prebuilt
        URL https://github.com/KeyWorksRW/kwxFFI/releases/download/kwxffi-${kwxffi_prebuilt_lane}-latest/kwxffi-${kwxffi_prebuilt_lane}-Release.tar.xz
        DOWNLOAD_NO_PROGRESS TRUE
    )
    FetchContent_MakeAvailable(kwxffi_prebuilt)
    set(KWXFFI_USE_PREBUILT "${kwxffi_prebuilt_SOURCE_DIR}" CACHE PATH
        "Extracted prebuilt kwxFFI + wxWidgets tree" FORCE)
endif()

# kwxFFI is built as a STATIC library and linked into kwxGO.a.

message( STATUS "Fetching kwxFFI and wxWidgets (this may take awhile) ..." )

FetchContent_Declare(
    kwxFFI
    GIT_REPOSITORY https://github.com/KeyWorksRW/kwxFFI.git
    GIT_TAG origin/main
    GIT_SHALLOW TRUE
    UPDATE_DISCONNECTED FALSE  # Explicitly enable updates
)

message( NOTICE "Configuring kwxFFI..." )

FetchContent_MakeAvailable( kwxFFI )

# Build kwxFFI without DLL-export decorations (static library, no dllexport needed).

message( NOTICE "kwxFFI has been fetched and configured." )
message( STATUS "kwxFFI sources: " ${kwxFFI_SOURCE_DIR} )

# ###################### kwxgen — Go binding generator #######################

# kwxFFI's own CMakeLists.txt already does add_subdirectory(kwxgen), so the
# `kwxgen` target exists here; do NOT add it again. The generator source moved
# from kwxFFI/tools/kwxgen to kwxFFI/kwxgen.

# Every kwxFFI include participates in the parsed surface (kwx_classes.h pulls
# in the per-area headers), so glob them to keep the dependency list honest.
file( GLOB KWXFFI_HEADERS CONFIGURE_DEPENDS ${kwxFFI_SOURCE_DIR}/include/*.h )
set( KWXFFI_DEFS ${kwxFFI_SOURCE_DIR}/src/kwx_defs.cpp )

# kwxgen loads kwxgen.config.json from the current working directory, so run it
# from the source root. Explicit arguments below override the config file.
set( KWXGEN_STAMP ${CMAKE_BINARY_DIR}/kwxgen.stamp )

add_custom_command(
    OUTPUT  ${KWXGEN_STAMP}
    COMMAND kwxgen generate
                --headers ${kwxFFI_SOURCE_DIR}/include
                --defs    ${KWXFFI_DEFS}
                --lang    go
                --out     ${CMAKE_SOURCE_DIR}/wx
    COMMAND ${CMAKE_COMMAND} -E touch ${KWXGEN_STAMP}
    WORKING_DIRECTORY ${CMAKE_SOURCE_DIR}
    DEPENDS kwxgen ${KWXFFI_HEADERS} ${KWXFFI_DEFS}
            ${CMAKE_SOURCE_DIR}/kwxgen.config.json
    COMMENT "Generating Go bindings via kwxgen"
    VERBATIM
)

add_custom_target( generate_go_bindings ALL DEPENDS ${KWXGEN_STAMP} )

# Define wxWidgets paths (kwxFFI fetches wxWidgets as a subdependency)
# These match the FetchContent directory structure, except in prebuilt mode
# where the bundle shim publishes the extracted wxWidgets tree.
if( KWXFFI_USE_PREBUILT )
    set( WX_SRC_DIR ${wxWidgets_SOURCE_DIR} )
    set( WX_BUILD_DIR ${wxWidgets_BUILD_DIR} )
else()
    set( WX_SRC_DIR ${CMAKE_BINARY_DIR}/_deps/wxwidgets-src )
    set( WX_BUILD_DIR ${CMAKE_BINARY_DIR}/_deps/wxwidgets-build )
    if( WIN32 )
        set( WX_LIB_DIR "${WX_BUILD_DIR}/lib/vc_x64_lib" )
    endif()
endif()
message( STATUS "wxWidgets sources: " ${WX_SRC_DIR} )
message( STATUS "wxWidgets build: " ${WX_BUILD_DIR} )

# ###################### kwxGO Library Target #######################

# kwxGO.a = go_events.cpp compiled against kwxFFI and wxWidgets headers.
# CGo links against kwxGO.a, kwxFFI.a, and wxWidgets .a libs at Go build time.
# The kwxApp_* bridge lives in kwxFFI (include/kwxapp_host.h), so kwxGO carries
# no application-lifecycle copy of its own.
add_library( kwxGO STATIC
    src/go_events.cpp
)

# Declare link dependencies so CMake propagates them to dependents.
target_link_libraries( kwxGO PRIVATE kwxFFI )

# kwx_wrapper.h is in the kwxFFI include directory (needed by go_events.cpp)
target_include_directories( kwxGO PRIVATE
    ${kwxFFI_SOURCE_DIR}/include
)

# Include wxWidgets headers for go_events.cpp (it includes <wx/wx.h>)
target_include_directories( kwxGO PRIVATE
    ${WX_SRC_DIR}/include
)
if( WIN32 )
    target_include_directories( kwxGO PRIVATE
        ${WX_LIB_DIR}/mswu
    )
elseif( APPLE )
    target_include_directories( kwxGO PRIVATE
        ${WX_BUILD_DIR}/lib/osx_cocoa-unicode-static
    )
elseif( UNIX )
    target_include_directories( kwxGO PRIVATE
        ${WX_BUILD_DIR}/lib/gtk3_unixu-3.3/include
    )
else()
    message( FATAL_ERROR "Unsupported platform: Only WIN32, APPLE, or UNIX are supported." )
endif()
# Output kwxGO.a to lib/$<CONFIG>
set_target_properties( kwxGO PROPERTIES
    ARCHIVE_OUTPUT_DIRECTORY ${PROJECT_SOURCE_DIR}/lib/$<CONFIG>
)

# ###################### Examples ######################

include( cmake/functions.cmake )

# ###################### Packaging: Merged Archive #######################
#
# `libkwxall.a` is for release packaging only — it merges kwxGO, kwxFFI and every
# wxWidgets static archive into one file, so a released binding needs a single
# library to link against and the linker can resolve wx symbols without
# -Wl,--start-group rescanning.
# Member-level granularity is preserved, so the size of the final executable is
# identical to linking the separate archives.
# The merge is toolchain/ABI-locked, so one bundle must be produced per
# compiler + platform.
#
# Deliberately NOT part of ALL and not a dependency of any other target: ordinary
# development builds never pay for it. Build it explicitly with `ninja kwxall`.
if(TARGET kwxGO AND TARGET kwxFFI)
    kwx_wx_archive_genexes(_kwxall_wx_archives)

    set(_kwxall_inputs
        $<TARGET_LINKER_FILE:kwxGO>
        $<TARGET_LINKER_FILE:kwxFFI>
        ${_kwxall_wx_archives}
    )

    add_custom_target(kwxall
        COMMAND ${CMAKE_COMMAND}
            "-DOUT_ARCHIVE=${PROJECT_SOURCE_DIR}/lib/$<CONFIG>/libkwxall.a"
            "-DIN_ARCHIVES=${_kwxall_inputs}"
            "-DAR_TOOL=${CMAKE_AR}"
            -P ${PROJECT_SOURCE_DIR}/cmake/MergeArchives.cmake
        DEPENDS kwxGO kwxFFI
        WORKING_DIRECTORY ${CMAKE_BINARY_DIR}
        COMMENT "Merging kwxGO + kwxFFI + wxWidgets archives into libkwxall.a"
        VERBATIM
    )
endif()

# ###################### Packaging: Consumer Bundle #######################
#
# `kwxbundle` stages the release bundle documented in docs/release-layout.md
# (wx/, kwxFFI/include/, lib/Release/libkwxall.a, go.mod, kwxgo-bundle.json)
# and writes bin/Release/kwxgo-<lane>.tar.gz plus a .sha256 sidecar. The kwxgo
# CLI consumes that archive; the GitHub release workflow uploads it.
#
# Like kwxall, this is NOT part of ALL: packagers request it explicitly.
#
# Lane ids follow docs/release-layout.md. Windows rejects MSVC, so the only
# Windows lanes are the MinGW-targeted clang and GCC toolchains.
if(TARGET kwxGO AND TARGET kwxFFI)
    if(WIN32)
        if(CMAKE_CXX_COMPILER_ID MATCHES "Clang")
            set(_kwxbundle_lane windows-amd64-clang-mingw)
        else()
            set(_kwxbundle_lane windows-amd64-gcc-mingw)
        endif()
    elseif(APPLE)
        set(_kwxbundle_lane darwin-arm64-clang)
    else()
        set(_kwxbundle_lane linux-amd64-gcc)
    endif()

    set(_kwxbundle_archive ${PROJECT_SOURCE_DIR}/bin/Release/kwxgo-${_kwxbundle_lane}.tar.gz)

    add_custom_target(kwxbundle
        COMMAND ${CMAKE_COMMAND}
            "-DSTAGE_DIR=${CMAKE_BINARY_DIR}/bundle-stage"
            "-DARCHIVE=${_kwxbundle_archive}"
            "-DLANE=${_kwxbundle_lane}"
            "-DVERSION=${PROJECT_VERSION}"
            "-DWX_SOURCE_DIR=${PROJECT_SOURCE_DIR}/wx"
            "-DKWXFFI_INCLUDE_DIR=${kwxFFI_SOURCE_DIR}/include"
            "-DWXALL_ARCHIVE=${PROJECT_SOURCE_DIR}/lib/$<CONFIG>/libkwxall.a"
            "-DGOMOD=${PROJECT_SOURCE_DIR}/go.mod"
            -P ${PROJECT_SOURCE_DIR}/cmake/MakeBundle.cmake
        DEPENDS kwxall generate_go_bindings
        WORKING_DIRECTORY ${CMAKE_BINARY_DIR}
        COMMENT "Packaging consumer bundle (${_kwxbundle_lane})"
        VERBATIM
    )
endif()

go_example(minimal)
go_example(demo)

# Samples live under samples/ rather than examples/, but use the same helper.
# calendar.rc → calendar_windows.syso is part of the target, so `ninja calendar`
# produces a runnable bin/Release/calendar.exe whose embedded manifest enables
# Common Controls v6 (otherwise wxWidgets pops up a warning dialog at startup and
# every control looks like Windows 2000). On macOS/Linux no resource step runs
# and go build ignores the _windows-suffixed .syso entirely.
go_program(samples/calendar calendar bin/Release/calendar)

# ###################### Build Summary #######################

message( STATUS "" )
message( STATUS "kwxGO CMake Configuration:" )
message( STATUS "  Library output:        ${PROJECT_SOURCE_DIR}/lib/$<CONFIG>" )
message( STATUS "    - kwxGO.a (static: go_events + transitive kwxFFI/wxWidgets)" )
message( STATUS "    - kwxall.a (packaging only, target 'kwxall', not part of ALL)" )
message( STATUS "  kwxFFI sources:        ${kwxFFI_SOURCE_DIR}" )
message( STATUS "  wxWidgets sources:     ${WX_SRC_DIR}" )
message( STATUS "  wxWidgets build:       ${WX_BUILD_DIR}" )
