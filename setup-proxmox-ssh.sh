#!/bin/bash
# Setup SSH on Proxmox host
# Run this script ON the Proxmox machine (192.168.1.203)
# Via web console: Datacenter → super → Shell, then paste this script

set -e

echo "=== Installing OpenSSH Server ==="
apt update
apt install -y openssh-server

echo ""
echo "=== Configuring SSH ==="
mkdir -p /etc/ssh/sshd_config.d

cat > /etc/ssh/sshd_config.d/99-allow-root.conf << 'EOF'
PasswordAuthentication yes
PermitRootLogin yes
PubkeyAuthentication yes
EOF

echo ""
echo "=== Setting up authorized_keys ==="
mkdir -p /root/.ssh
chmod 700 /root/.ssh

cat > /root/.ssh/authorized_keys << 'EOF'
ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGVfBH6qTWmCXBxopJA8811E3JH/IwtdSTDpuLxKFtxT taky@takym2
EOF

chmod 600 /root/.ssh/authorized_keys
chown root:root /root/.ssh/authorized_keys

echo ""
echo "=== Restarting SSH service ==="
systemctl restart ssh
systemctl enable ssh

echo ""
echo "=== Verification ==="
echo "SSH Status:"
systemctl status ssh --no-pager | head -5

echo ""
echo "Authorized Keys:"
cat /root/.ssh/authorized_keys

echo ""
echo "SSH Listening:"
ss -tlnp | grep :22 || netstat -tlnp | grep :22

echo ""
echo "=== Setup Complete ==="
echo "From your Mac, test with:"
echo "  ssh -i ~/.ssh/proxmox root@192.168.1.203 hostname"
