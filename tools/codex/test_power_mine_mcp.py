import json
import os
import unittest
from unittest.mock import Mock, patch

import power_mine_mcp as pm


class MultiplayerTests(unittest.TestCase):
    @patch.object(pm, "find_profile", return_value={"id": "test"})
    @patch.object(pm, "find_power_mine_binary", return_value=["power-mine"])
    @patch.object(pm.subprocess, "run", return_value=Mock(stdout='{"ok":true}', stderr="", returncode=0))
    def test_guest_launch_uses_own_port_and_directory(self, run, _binary, _profile):
        with patch.dict(os.environ, POWER_MINE_AGENT_PORT="39276"):
            pm.call_tool("launch_profile", {
                "quick_play_multiplayer": "127.0.0.1:25565", "offline_name": "Guest",
                "game_dir": "/tmp/guest world", "agent_port": 39277,
            })
            self.assertEqual(os.environ["POWER_MINE_AGENT_PORT"], "39276")
            self.assertEqual(run.call_args.kwargs["env"]["POWER_MINE_AGENT_PORT"], "39277")
            self.assertEqual(run.call_args.args[0][-6:], [
                "--quick-play-multiplayer", "127.0.0.1:25565",
                "--offline-name", "Guest", "--game-dir", "/tmp/guest world",
            ])
            pm.call_tool("launch_profile", {})
            self.assertIsNone(run.call_args.kwargs["env"])

    @patch.object(pm, "find_profile", return_value={"id": "test"})
    @patch.object(pm.subprocess, "run")
    def test_invalid_launch_does_not_start_client(self, run, _profile):
        for port in (0, 65536, True):
            with self.assertRaisesRegex(ValueError, "agent_port"):
                pm.call_tool("launch_profile", {"agent_port": port})
        with self.assertRaisesRegex(ValueError, "Quick Play"):
            pm.call_tool("launch_profile", {"quick_play_singleplayer": "world", "quick_play_multiplayer": "host"})
        run.assert_not_called()

    @patch.object(pm, "agent_http_request")
    def test_wait_stops_on_disconnect_or_join(self, request):
        for state, expected in [
            ({"loaded": False, "disconnectMessage": "Failed to log in"}, "disconnected"),
            ({"loaded": True, "playerNames": ["Player", "Guest"]}, "loaded"),
        ]:
            request.side_effect = [{"ok": True}, state]
            result = pm.call_tool("agent_state", {"port": 39277, "wait_seconds": 30})
            data = json.loads(result["content"][0]["text"])
            self.assertEqual(data["status"], expected)
            self.assertEqual(data["ok"], expected == "loaded")
            self.assertEqual(data["state"], state)
            request.assert_called_with("/state", port=39277, token=None)

    @patch.object(pm, "agent_http_request", return_value={"loaded": False})
    def test_immediate_state_preserves_original_response(self, request):
        self.assertEqual(pm.agent_state(39277, None), {"loaded": False})
        request.assert_called_once_with("/state", port=39277, token=None)
