# Managed by chemOrc - Apache + Shibboleth SP image
# BASE_IMAGE comes from the proxy's compose.yml (build.args), which chemOrc
# fills in from its pinned Debian release (ImageShibbolethBase in
# engine/core.go). chemOrc rebuilds this image with --pull --no-cache on
# every `advanced proxy configure`, so Debian's security updates arrive.
ARG BASE_IMAGE
FROM ${BASE_IMAGE}
# upgrade: the base image's own packages (libc, OpenSSL, ...) get the
# security updates published since the base image was built.
RUN apt-get update && \
    apt-get upgrade -y && \
    apt-get install -y --no-install-recommends apache2 libapache2-mod-shib supervisor ca-certificates && \
    a2enmod proxy proxy_http rewrite headers ssl && \
    rm -rf /var/lib/apt/lists/*
# libapache2-mod-shib/shibboleth-sp-utils ship a systemd-tmpfiles rule
# (/usr/lib/tmpfiles.d/shibboleth-sp-utils.conf) creating /run/shibboleth —
# never applied without systemd, so shibd fails to bind its Unix socket
# there on first start (confirmed via real container testing). Create it
# explicitly at build time instead.
RUN mkdir -p /run/shibboleth && chown _shibd:_shibd /run/shibboleth
# chemOrc's generated httpd.conf (engine/proxy.go's generateApacheConf)
# uses the same ServerRoot/module-path conventions as the stock httpd:alpine
# image this Dockerfile replaces (ServerRoot "/usr/local/apache2", LoadModule
# paths relative to it, TypesConfig .../conf/mime.types) so the exact same
# generated file works unmodified on both images - confirmed via real
# container testing that Debian's apache2 module .so filenames match
# httpd:alpine's one-for-one (both build from the same upstream Apache
# source). ./httpd.conf is bind-mounted only onto the single file
# /usr/local/apache2/conf/httpd.conf (see generateApacheCompose) - it does
# not affect sibling files created here in the same directory.
RUN mkdir -p /usr/local/apache2/conf && \
    ln -s /usr/lib/apache2/modules /usr/local/apache2/modules && \
    ln -s /etc/mime.types /usr/local/apache2/conf/mime.types
COPY supervisord.conf /etc/supervisor/conf.d/chemorc.conf
EXPOSE 80 443
# The certbot container asks this container to reload its certificates with
# USR1, as it does with the plain Apache image. Signals reach the first
# process only, and supervisord ignores USR1, so a shell in front of it hands
# USR1 to Apache (a graceful reload: open connections and shibd stay) and
# the stop signal to supervisord.
CMD ["/bin/sh", "-c", "trap 'supervisorctl signal USR1 apache2' USR1; trap 'kill -TERM $child' TERM INT; /usr/bin/supervisord -n -c /etc/supervisor/supervisord.conf & child=$!; while kill -0 $child 2>/dev/null; do wait $child; done"]
