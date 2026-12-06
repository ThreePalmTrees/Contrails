# Linux build dependencies, shared by the release workflow, buildLinux.sh and
# scripts/check-builds.sh, so the local check and CI cannot drift apart.

# Packages the release job installs with apt.
CI_APT_PACKAGES="libgtk-3-dev libwebkit2gtk-4.1-dev"

# pkg-config modules those packages (and what they pull in) provide.
# Update this together with CI_APT_PACKAGES.
CI_PKGCONFIG_MODULES="gtk+-3.0 gdk-3.0 glib-2.0 gobject-2.0 gio-2.0 gio-unix-2.0 x11 webkit2gtk-4.1 javascriptcoregtk-4.1 libsoup-3.0"

# Wails CLI version and the build tags it is installed with.
# gtk3: on Linux the CLI otherwise links GTK 4 / WebKitGTK 6.0.
CI_WAILS3_VERSION="v3.1.0"
CI_WAILS3_TAGS="gtk3"

# Build tags for the Linux app (GTK 3 + WebKit2GTK 4.1).
LINUX_APP_TAGS="gtk3"
