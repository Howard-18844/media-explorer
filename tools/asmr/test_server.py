"""python -m unittest, without the models."""
import io
import unittest
import wave

import server


class Times(unittest.TestCase):
    def test_stretches(self):
        got = server.stretches([0] * 50 + [0.9] * 50 + [0.2] * 100 + [0.9] * 5 + [0] * 45 + [0.6] * 50, 6.0)
        self.assertEqual([[round(x, 2) for x in s] for s in got], [[0.8, 2.2], [4.8, 6.0]])

    def test_pieces(self):
        self.assertEqual(server.pieces([[0, 5], [6, 9], [20, 25]]), [[[0, 5], [6, 9]], [[20, 25]]])
        self.assertEqual([p[0] for p in server.pieces([[0, 70]])], [[0, 29], [29, 58], [58, 70]])
        for p in server.pieces([[i * 4, i * 4 + 3] for i in range(40)]):
            self.assertLessEqual(p[-1][1] - p[0][0], 29)

    def test_fit(self):
        self.assertEqual(server.fit(0, 10, [[4, 6], [20, 22]]), (4, 6))
        self.assertIsNone(server.fit(7, 8, [[4, 6]]))

    def test_form(self):
        w = io.BytesIO()
        with wave.open(w, "wb") as f:
            f.setnchannels(1), f.setsampwidth(2), f.setframerate(16000), f.writeframes(b"\r\n\x00\x40" * 100)
        body = (b"--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"part.wav\"\r\n"
                b"Content-Type: application/octet-stream\r\n\r\n" + w.getvalue() +
                b"\r\n--b\r\nContent-Disposition: form-data; name=\"task\"\r\n\r\ntranslate\r\n--b--\r\n")
        got = server.form("multipart/form-data; boundary=b", body)
        self.assertEqual(got["task"], b"translate")
        self.assertEqual(got["file"], w.getvalue())
        self.assertEqual(len(server.read_wav(got["file"])), 200)


if __name__ == "__main__":
    unittest.main()
