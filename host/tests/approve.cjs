// For a standalone run approve manually in the Mac app. The isolated test
// runner accepts only codes supplied by its own Chrome subprocess.
module.exports = async function approve(page) {
  page.on("pageerror", (err) => console.error(err.message));
  await page.locator("#pairButton").click({ timeout: 10000 });
  await page.locator("#pairCode").waitFor();
  const code = await page.locator("#pairCode").textContent();
  if (process.send) process.send({ code });
  else console.log("Mac에서 이 번호를 확인하고 승인하세요.", code);
  await page
    .locator("#app")
    .waitFor({ timeout: process.send ? 12000 : 110000 });
};
