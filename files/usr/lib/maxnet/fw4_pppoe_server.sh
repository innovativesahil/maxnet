#!/bin/sh
# Manage nftables firewall rules for OpenWrt PPPoE Server subscribers (ppp*, excluding pppoe-wan).
CONF_SERVER="/etc/pppoe-server.json"
COMMENT_TAG="maxnet-pppoe-srv"

cleanup_rules() {
    local chain h
    for chain in input forward; do
        for h in $(nft -a list chain inet fw4 "$chain" 2>/dev/null | awk -v tag="$COMMENT_TAG" '$0 ~ tag {print $NF}'); do
            nft delete rule inet fw4 "$chain" handle "$h" 2>/dev/null || true
        done
    done
}

cleanup_rules

ENABLED="false"
if [ -f "$CONF_SERVER" ] && command -v jq >/dev/null 2>&1; then
    ENABLED=$(jq -r '.server_enabled // false' "$CONF_SERVER" 2>/dev/null || echo "false")
fi
[ "$ENABLED" = "true" ] || exit 0
command -v nft >/dev/null 2>&1 || exit 0

IN_POS=$(nft -a list chain inet fw4 input 2>/dev/null | awk '/jump handle_reject/{print $NF; exit}')
if [ -n "$IN_POS" ]; then
    nft insert rule inet fw4 input position "$IN_POS" iifname "ppp*" iifname != "pppoe-wan" counter accept comment "\"$COMMENT_TAG\"" 2>/dev/null || true
fi

FWD_POS=$(nft -a list chain inet fw4 forward 2>/dev/null | awk '/jump handle_reject/{print $NF; exit}')
if [ -n "$FWD_POS" ]; then
    nft insert rule inet fw4 forward position "$FWD_POS" oifname "ppp*" oifname != "pppoe-wan" counter accept comment "\"$COMMENT_TAG\"" 2>/dev/null || true
    nft insert rule inet fw4 forward position "$FWD_POS" iifname "ppp*" iifname != "pppoe-wan" counter accept comment "\"$COMMENT_TAG\"" 2>/dev/null || true
fi

exit 0
